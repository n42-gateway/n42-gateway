/*
Copyright 2026 The N42 Gateway Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package converters

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	networking "k8s.io/api/networking/v1"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gwapischeme "sigs.k8s.io/gateway-api/pkg/client/clientset/versioned/scheme"

	conv_helper "github.com/n42-gateway/n42-gateway/pkg/converters/helper_test"
	"github.com/n42-gateway/n42-gateway/pkg/converters/tracker"
	convtypes "github.com/n42-gateway/n42-gateway/pkg/converters/types"
	"github.com/n42-gateway/n42-gateway/pkg/haproxy"
	types_helper "github.com/n42-gateway/n42-gateway/pkg/types/helper_test"
	"github.com/n42-gateway/n42-gateway/pkg/utils"
)

const logSync = `
INFO syncing Global configurations
INFO syncing Gateway API resources
INFO syncing Ingress API resources`

// only a partial sync logs the hosts and backends that it rebuilds
const logPartialSync = logSync + `
INFO-V(2) syncing %d host(s) and %d backend(s)`

func TestSyncChangedResource(t *testing.T) {
	testCases := map[string]struct {
		config     func(c *testConfig)
		change     func(c *testConfig, changed *convtypes.ChangedObjects)
		expLogging string
		expRebuilt []string
		expBacks   string
	}{
		"service used only by an HTTPRoute": {
			config: func(c *testConfig) {
				c.createIngress("app", "echo1")
				c.createHTTPRoute("web", "echo2")
			},
			change: func(c *testConfig, changed *convtypes.ChangedObjects) {
				c.annotateService("default/echo2", "balance-algorithm", "leastconn")
				changed.Links = convtypes.TrackingLinks{convtypes.ResourceService: {"default/echo2"}}
			},
			expLogging: logSync,
			expRebuilt: []string{"default_echo1_8080", "default_web__rule0"},
			expBacks: `
- id: default_echo1_8080
  endpoints:
  - ip: 172.17.0.11
    port: 8080
  balancealgorithm: random(2)
- id: default_web__rule0
  endpoints:
  - ip: 172.17.0.12
    port: 8080
  balancealgorithm: leastconn
`,
		},
		"service used by an Ingress and an HTTPRoute": {
			config: func(c *testConfig) {
				c.createIngress("app", "echo1")
				c.createHTTPRoute("web", "echo1")
			},
			change: func(c *testConfig, changed *convtypes.ChangedObjects) {
				c.annotateService("default/echo1", "balance-algorithm", "leastconn")
				changed.Links = convtypes.TrackingLinks{convtypes.ResourceService: {"default/echo1"}}
			},
			expLogging: logSync,
			expRebuilt: []string{"default_echo1_8080", "default_web__rule0"},
			expBacks: `
- id: default_echo1_8080
  endpoints:
  - ip: 172.17.0.11
    port: 8080
  balancealgorithm: leastconn
- id: default_web__rule0
  endpoints:
  - ip: 172.17.0.11
    port: 8080
  balancealgorithm: leastconn
`,
		},
		"service used only by an Ingress beside an HTTPRoute": {
			config: func(c *testConfig) {
				c.createIngress("app", "echo1")
				c.createHTTPRoute("web", "echo2")
			},
			change: func(c *testConfig, changed *convtypes.ChangedObjects) {
				c.annotateService("default/echo1", "balance-algorithm", "leastconn")
				changed.Links = convtypes.TrackingLinks{convtypes.ResourceService: {"default/echo1"}}
			},
			expLogging: fmt.Sprintf(logPartialSync, 1, 1),
			expRebuilt: []string{"default_echo1_8080"},
			expBacks: `
- id: default_echo1_8080
  endpoints:
  - ip: 172.17.0.11
    port: 8080
  balancealgorithm: leastconn
- id: default_web__rule0
  endpoints:
  - ip: 172.17.0.12
    port: 8080
  balancealgorithm: random(2)
`,
		},
		"new Ingress with the hostname of an HTTPRoute": {
			config: func(c *testConfig) {
				c.createIngress("app", "echo1")
				c.createHTTPRoute("web", "echo2")
			},
			change: func(c *testConfig, changed *convtypes.ChangedObjects) {
				changed.IngressesAdd = []*networking.Ingress{c.createIngress("web", "echo1")}
				changed.Links = convtypes.TrackingLinks{convtypes.ResourceIngress: {"default/web"}}
			},
			expLogging: fmt.Sprintf(logPartialSync, 2, 1),
			expRebuilt: []string{"default_echo1_8080"},
			expBacks: `
- id: default_echo1_8080
  endpoints:
  - ip: 172.17.0.11
    port: 8080
  balancealgorithm: random(2)
- id: default_web__rule0
  endpoints:
  - ip: 172.17.0.12
    port: 8080
  balancealgorithm: random(2)
`,
		},
		"new Ingress without a hostname beside a TCPRoute": {
			config: func(c *testConfig) {
				c.createIngress("app", "echo1")
				c.createTCPRoute("pg", "echo2")
			},
			change: func(c *testConfig, changed *convtypes.ChangedObjects) {
				ing := c.createIngress("new", "echo1")
				ing.Spec.Rules[0].Host = ""
				changed.IngressesAdd = []*networking.Ingress{ing}
				changed.Links = convtypes.TrackingLinks{convtypes.ResourceIngress: {"default/new"}}
			},
			expLogging: fmt.Sprintf(logPartialSync, 2, 1),
			expRebuilt: []string{"default_echo1_8080"},
			expBacks: `
- id: default_echo1_8080
  endpoints:
  - ip: 172.17.0.11
    port: 8080
  balancealgorithm: random(2)
- id: default_pg__tcprule0
  endpoints:
  - ip: 172.17.0.12
    port: 8080
  balancealgorithm: random(2)
  modetcp: true
`,
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			c := setup(t)
			c.createService("default/echo1", "172.17.0.11")
			c.createService("default/echo2", "172.17.0.12")
			c.createGateway()
			test.config(c)
			c.sync(&convtypes.ChangedObjects{
				NeedFullSync:           true,
				GlobalConfigMapDataNew: map[string]string{},
				Links:                  convtypes.TrackingLinks{},
			})
			c.hconfig.Commit()
			c.logger.Logging = []string{}

			changed := &convtypes.ChangedObjects{GlobalConfigMapDataCur: map[string]string{}}
			test.change(c, changed)
			c.sync(changed)

			c.logger.CompareLogging(test.expLogging)
			assert.Equal(t, test.expRebuilt, slices.Sorted(maps.Keys(c.hconfig.Backends().ItemsAdd())), "rebuilt backends")
			assert.Equal(t, strings.TrimPrefix(test.expBacks, "\n"), conv_helper.MarshalBackends(c.hconfig.Backends().BuildSortedItems()...))
		})
	}
}

type testConfig struct {
	t       *testing.T
	cache   *conv_helper.CacheMock
	logger  *types_helper.LoggerMock
	tracker convtypes.Tracker
	hconfig haproxy.Config
}

func setup(t *testing.T) *testConfig {
	logger := types_helper.NewLoggerMock(t)
	tracker := tracker.NewTracker()
	return &testConfig{
		t:       t,
		cache:   conv_helper.NewCacheMock(tracker),
		logger:  logger,
		tracker: tracker,
		hconfig: haproxy.CreateInstance(logger, haproxy.InstanceOptions{}).Config(),
	}
}

const annotationPrefix = "n42-gateway.github.io"

func (c *testConfig) sync(changed *convtypes.ChangedObjects) {
	c.t.Helper()
	options := &convtypes.ConverterOptions{
		Cache:            c.cache,
		Logger:           c.logger,
		Tracker:          c.tracker,
		DynamicConfig:    &convtypes.DynamicConfig{},
		DefaultCrtSecret: "system/ingress-default",
		AnnotationPrefix: []string{annotationPrefix},
		WatchIngress:     true,
		HasGateway:       true,
		HasTCPRoute:      true,
	}
	err := NewConverter(utils.NewTimer(nil), c.hconfig, changed, options).Sync()
	require.NoError(c.t, err)
}

func (c *testConfig) createService(name, ip string) {
	svc, eps := conv_helper.CreateService(name, "8080", ip)
	c.cache.SvcList = append(c.cache.SvcList, svc)
	c.cache.EpsList[name] = eps
}

func (c *testConfig) annotateService(name, key, value string) {
	c.t.Helper()
	svc, err := c.cache.GetService("", name)
	require.NoError(c.t, err)
	if svc.Annotations == nil {
		svc.Annotations = map[string]string{}
	}
	svc.Annotations[annotationPrefix+"/"+key] = value
}

func (c *testConfig) createIngress(name, service string) *networking.Ingress {
	ing := conv_helper.CreateObject(`
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: ` + name + `
  namespace: default
spec:
  rules:
  - host: ` + name + `.local
    http:
      paths:
      - path: /
        backend:
          service:
            name: ` + service + `
            port:
              number: 8080`).(*networking.Ingress)
	c.cache.IngList = append(c.cache.IngList, ing)
	return ing
}

func (c *testConfig) createGateway() {
	class := c.createGatewayObject(`
apiVersion: gateway.networking.k8s.io/v1
kind: GatewayClass
metadata:
  name: haproxy
spec:
  controllerName: n42-gateway.github.io/controller`).(*gatewayv1.GatewayClass)
	c.cache.GatewayClassMap[gatewayv1.ObjectName(class.Name)] = class
	gw := c.createGatewayObject(`
apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata:
  name: web
  namespace: default
spec:
  gatewayClassName: haproxy
  listeners:
  - name: l1
    port: 80
    protocol: HTTP
    allowedRoutes:
      namespaces:
        from: Same
  - name: pg
    port: 5432
    protocol: TCP
    allowedRoutes:
      namespaces:
        from: Same`).(*gatewayv1.Gateway)
	c.cache.GatewayList = append(c.cache.GatewayList, gw)
}

func (c *testConfig) createHTTPRoute(name, service string) {
	route := c.createGatewayObject(`
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: ` + name + `
  namespace: default
spec:
  parentRefs:
  - name: web
    sectionName: l1
  hostnames:
  - ` + name + `.local
  rules:
  - backendRefs:
    - name: ` + service + `
      port: 8080`).(*gatewayv1.HTTPRoute)
	c.cache.HTTPRouteList = append(c.cache.HTTPRouteList, route)
}

func (c *testConfig) createTCPRoute(name, service string) {
	route := c.createGatewayObject(`
apiVersion: gateway.networking.k8s.io/v1
kind: TCPRoute
metadata:
  name: ` + name + `
  namespace: default
spec:
  parentRefs:
  - name: web
    sectionName: pg
  rules:
  - backendRefs:
    - name: ` + service + `
      port: 8080`).(*gatewayv1.TCPRoute)
	c.cache.TCPRouteList = append(c.cache.TCPRouteList, route)
}

func (c *testConfig) createGatewayObject(cfg string) any {
	c.t.Helper()
	obj, _, err := gwapischeme.Codecs.UniversalDeserializer().Decode([]byte(cfg), nil, nil)
	require.NoError(c.t, err)
	return obj
}
