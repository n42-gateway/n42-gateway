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

package services

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	networking "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
)

const (
	testController  = "n42-gateway.github.io/controller"
	otherController = "example.com/other"
)

var (
	gkIngress   = schema.GroupKind{Group: "networking.k8s.io", Kind: "Ingress"}
	gkConfigMap = schema.GroupKind{Kind: "ConfigMap"}
)

func jsonOf(t *testing.T, obj any) []byte {
	t.Helper()
	data, err := json.Marshal(obj)
	require.NoError(t, err)
	return data
}

func ingressOfClass(class string) *networking.Ingress {
	return &networking.Ingress{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "app"},
		Spec:       networking.IngressSpec{IngressClassName: ptr.To(class)},
	}
}

func newTestWatcher(mutate func(*config.Config)) *ConfigChecker {
	scheme := testScheme()
	cli := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		&networking.IngressClass{ObjectMeta: metav1.ObjectMeta{Name: "n42"}, Spec: networking.IngressClassSpec{Controller: testController}},
		&networking.IngressClass{ObjectMeta: metav1.ObjectMeta{Name: "other"}, Spec: networking.IngressClassSpec{Controller: otherController}},
		&gatewayv1.GatewayClass{ObjectMeta: metav1.ObjectMeta{Name: "n42"}, Spec: gatewayv1.GatewayClassSpec{ControllerName: testController}},
		&gatewayv1.GatewayClass{ObjectMeta: metav1.ObjectMeta{Name: "other"}, Spec: gatewayv1.GatewayClassSpec{ControllerName: otherController}},
		&gatewayv1.Gateway{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "gw"}, Spec: gatewayv1.GatewaySpec{GatewayClassName: "n42"}},
		&gatewayv1.Gateway{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "gw-other"}, Spec: gatewayv1.GatewaySpec{GatewayClassName: "other"}},
	).Build()
	cfg := &config.Config{
		Scheme:         scheme,
		ControllerName: testController,
		IngressClass:   "n42",
		WatchIngress:   true,
		HasGateway:     true,
		HasGatewayV1:   true,
		HasTLSRouteV1:  true,
		HasTCPRouteA2:  true,
	}
	if mutate != nil {
		mutate(cfg)
	}
	return &ConfigChecker{cfg: cfg, client: cli, sslCerts: CreateSSLCerts(cfg)}
}

func TestWatched(t *testing.T) {
	gkIngressClass := schema.GroupKind{Group: "networking.k8s.io", Kind: "IngressClass"}
	gkGateway := schema.GroupKind{Group: gatewayv1.GroupName, Kind: "Gateway"}
	gkGatewayClass := schema.GroupKind{Group: gatewayv1.GroupName, Kind: "GatewayClass"}
	gkTLSRoute := schema.GroupKind{Group: gatewayv1.GroupName, Kind: "TLSRoute"}
	gkTCPRoute := schema.GroupKind{Group: gatewayv1.GroupName, Kind: "TCPRoute"}
	gkReferenceGrant := schema.GroupKind{Group: gatewayv1.GroupName, Kind: "ReferenceGrant"}
	gkSecret := schema.GroupKind{Kind: "Secret"}
	gkEndpointSlice := schema.GroupKind{Group: "discovery.k8s.io", Kind: "EndpointSlice"}
	gkPod := schema.GroupKind{Kind: "Pod"}

	candidate := func(gk schema.GroupKind, namespace string, oldObject, object []byte) *Candidate {
		return &Candidate{GroupKind: gk, Namespace: namespace, Name: "c", OldObject: oldObject, Object: object}
	}
	ingress := func(class string) []byte {
		return jsonOf(t, ingressOfClass(class))
	}
	ingressClass := func(controller string) []byte {
		return jsonOf(t, &networking.IngressClass{ObjectMeta: metav1.ObjectMeta{Name: "c"}, Spec: networking.IngressClassSpec{Controller: controller}})
	}
	gateway := func(class string) []byte {
		return jsonOf(t, &gatewayv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "c"},
			Spec:       gatewayv1.GatewaySpec{GatewayClassName: gatewayv1.ObjectName(class)},
		})
	}
	gatewayClass := func(controller string) []byte {
		return jsonOf(t, &gatewayv1.GatewayClass{
			ObjectMeta: metav1.ObjectMeta{Name: "c"},
			Spec:       gatewayv1.GatewayClassSpec{ControllerName: gatewayv1.GatewayController(controller)},
		})
	}
	// every route kind has the same parentRefs field, the only one that Watched reads
	route := func(parentRefs ...gatewayv1.ParentReference) []byte {
		return jsonOf(t, map[string]any{"spec": gatewayv1.CommonRouteSpec{ParentRefs: parentRefs}})
	}
	to := func(gateway string) gatewayv1.ParentReference {
		return gatewayv1.ParentReference{Name: gatewayv1.ObjectName(gateway)}
	}
	toNamespace := func(namespace, gateway string) gatewayv1.ParentReference {
		return gatewayv1.ParentReference{Namespace: ptr.To(gatewayv1.Namespace(namespace)), Name: gatewayv1.ObjectName(gateway)}
	}
	toGroupKind := func(group, kind, name string) gatewayv1.ParentReference {
		return gatewayv1.ParentReference{Group: ptr.To(gatewayv1.Group(group)), Kind: ptr.To(gatewayv1.Kind(kind)), Name: gatewayv1.ObjectName(name)}
	}
	empty := []byte(`{}`)

	watchNamespace := func(cfg *config.Config) { cfg.WatchNamespace = "team" }
	noIngress := func(cfg *config.Config) { cfg.WatchIngress = false }
	noIngressClassAPI := func(cfg *config.Config) { cfg.DisableIngressClassAPI = true }
	// the versions stay on, or the cache facade would hide the decision of Watched
	noGateway := func(cfg *config.Config) { cfg.HasGateway = false }
	noTLSRoute := func(cfg *config.Config) { cfg.HasTLSRouteV1 = false }
	tlsRouteA2 := func(cfg *config.Config) { cfg.HasTLSRouteV1, cfg.HasTLSRouteA2 = false, true }
	tcpRouteV1 := func(cfg *config.Config) { cfg.HasTCPRouteA2, cfg.HasTCPRouteV1 = false, true }
	noTCPRoute := func(cfg *config.Config) { cfg.HasTCPRouteA2 = false }

	testCases := map[string]struct {
		cfg       func(*config.Config)
		candidate *Candidate
		exp       WatchResult
	}{
		"ingress of our class": {
			candidate: candidate(gkIngress, "default", nil, ingress("n42")),
			exp:       Watched,
		},
		"ingress of another class": {
			candidate: candidate(gkIngress, "default", nil, ingress("other")),
			exp:       NotWatched,
		},
		"ingress moved out of our class": {
			candidate: candidate(gkIngress, "default", ingress("n42"), ingress("other")),
			exp:       Watched,
		},
		"ingress moved into our class": {
			candidate: candidate(gkIngress, "default", ingress("other"), ingress("n42")),
			exp:       Watched,
		},
		"ingress stays in another class": {
			candidate: candidate(gkIngress, "default", ingress("other"), ingress("other")),
			exp:       NotWatched,
		},
		"deleted ingress of our class": {
			candidate: candidate(gkIngress, "default", ingress("n42"), nil),
			exp:       Watched,
		},
		"deleted ingress of another class": {
			candidate: candidate(gkIngress, "default", ingress("other"), nil),
			exp:       NotWatched,
		},
		"ingress outside the watched namespace": {
			cfg:       watchNamespace,
			candidate: candidate(gkIngress, "default", nil, ingress("n42")),
			exp:       NotWatched,
		},
		"ingress inside the watched namespace": {
			cfg:       watchNamespace,
			candidate: candidate(gkIngress, "team", nil, ingress("n42")),
			exp:       Watched,
		},
		"ingress without the ingress API": {
			cfg:       noIngress,
			candidate: candidate(gkIngress, "default", nil, ingress("n42")),
			exp:       NotWatched,
		},

		"ingressclass of our controller": {
			candidate: candidate(gkIngressClass, "", nil, ingressClass(testController)),
			exp:       Watched,
		},
		"ingressclass of another controller": {
			candidate: candidate(gkIngressClass, "", nil, ingressClass(otherController)),
			exp:       NotWatched,
		},
		"ingressclass moved out of our controller": {
			candidate: candidate(gkIngressClass, "", ingressClass(testController), ingressClass(otherController)),
			exp:       Watched,
		},
		"ingressclass moved into our controller": {
			candidate: candidate(gkIngressClass, "", ingressClass(otherController), ingressClass(testController)),
			exp:       Watched,
		},
		"deleted ingressclass of our controller": {
			candidate: candidate(gkIngressClass, "", ingressClass(testController), nil),
			exp:       Watched,
		},
		"deleted ingressclass of another controller": {
			candidate: candidate(gkIngressClass, "", ingressClass(otherController), nil),
			exp:       NotWatched,
		},
		"ingressclass with a watched namespace": {
			cfg:       watchNamespace,
			candidate: candidate(gkIngressClass, "", nil, ingressClass(testController)),
			exp:       Watched,
		},
		"ingressclass without the ingress API": {
			cfg:       noIngress,
			candidate: candidate(gkIngressClass, "", nil, ingressClass(testController)),
			exp:       NotWatched,
		},
		"ingressclass without the ingressclass API": {
			cfg:       noIngressClassAPI,
			candidate: candidate(gkIngressClass, "", nil, ingressClass(testController)),
			exp:       NotWatched,
		},

		"gateway of our class": {
			candidate: candidate(gkGateway, "default", nil, gateway("n42")),
			exp:       Watched,
		},
		"gateway of another class": {
			candidate: candidate(gkGateway, "default", nil, gateway("other")),
			exp:       NotWatched,
		},
		"gateway of an unknown class": {
			candidate: candidate(gkGateway, "default", nil, gateway("missing")),
			exp:       NotWatched,
		},
		"gateway moved out of our class": {
			candidate: candidate(gkGateway, "default", gateway("n42"), gateway("other")),
			exp:       Watched,
		},
		"gateway moved into our class": {
			candidate: candidate(gkGateway, "default", gateway("other"), gateway("n42")),
			exp:       Watched,
		},
		"deleted gateway of our class": {
			candidate: candidate(gkGateway, "default", gateway("n42"), nil),
			exp:       Watched,
		},
		"deleted gateway of another class": {
			candidate: candidate(gkGateway, "default", gateway("other"), nil),
			exp:       NotWatched,
		},
		"gateway outside the watched namespace": {
			cfg:       watchNamespace,
			candidate: candidate(gkGateway, "default", nil, gateway("n42")),
			exp:       NotWatched,
		},
		"gateway without the gateway API": {
			cfg:       noGateway,
			candidate: candidate(gkGateway, "default", nil, gateway("n42")),
			exp:       NotWatched,
		},

		"gatewayclass of our controller": {
			candidate: candidate(gkGatewayClass, "", nil, gatewayClass(testController)),
			exp:       Watched,
		},
		"gatewayclass of another controller": {
			candidate: candidate(gkGatewayClass, "", nil, gatewayClass(otherController)),
			exp:       NotWatched,
		},
		"gatewayclass moved out of our controller": {
			candidate: candidate(gkGatewayClass, "", gatewayClass(testController), gatewayClass(otherController)),
			exp:       Watched,
		},
		"gatewayclass moved into our controller": {
			candidate: candidate(gkGatewayClass, "", gatewayClass(otherController), gatewayClass(testController)),
			exp:       Watched,
		},
		"deleted gatewayclass of our controller": {
			candidate: candidate(gkGatewayClass, "", gatewayClass(testController), nil),
			exp:       Watched,
		},
		"deleted gatewayclass of another controller": {
			candidate: candidate(gkGatewayClass, "", gatewayClass(otherController), nil),
			exp:       NotWatched,
		},
		"gatewayclass with a watched namespace": {
			cfg:       watchNamespace,
			candidate: candidate(gkGatewayClass, "", nil, gatewayClass(testController)),
			exp:       Watched,
		},
		"gatewayclass without the gateway API": {
			cfg:       noGateway,
			candidate: candidate(gkGatewayClass, "", nil, gatewayClass(testController)),
			exp:       NotWatched,
		},

		"httproute to our gateway": {
			candidate: candidate(gkHTTPRoute, "default", nil, route(to("gw"))),
			exp:       Watched,
		},
		"httproute to an unknown gateway": {
			candidate: candidate(gkHTTPRoute, "default", nil, route(to("missing"))),
			exp:       NotWatched,
		},
		"httproute to a gateway of another class": {
			candidate: candidate(gkHTTPRoute, "default", nil, route(to("gw-other"))),
			exp:       NotWatched,
		},
		"httproute without a parent": {
			candidate: candidate(gkHTTPRoute, "default", nil, route()),
			exp:       NotWatched,
		},
		"httproute moved off our gateway": {
			candidate: candidate(gkHTTPRoute, "default", route(to("gw")), route(to("gw-other"))),
			exp:       Watched,
		},
		"httproute moved to our gateway": {
			candidate: candidate(gkHTTPRoute, "default", route(to("gw-other")), route(to("gw"))),
			exp:       Watched,
		},
		"deleted httproute to our gateway": {
			candidate: candidate(gkHTTPRoute, "default", route(to("gw")), nil),
			exp:       Watched,
		},
		"deleted httproute to a gateway of another class": {
			candidate: candidate(gkHTTPRoute, "default", route(to("gw-other")), nil),
			exp:       NotWatched,
		},
		"httproute to our gateway in another namespace": {
			candidate: candidate(gkHTTPRoute, "apps", nil, route(toNamespace("default", "gw"))),
			exp:       Watched,
		},
		"httproute to the name of our gateway in its own namespace": {
			candidate: candidate(gkHTTPRoute, "apps", nil, route(to("gw"))),
			exp:       NotWatched,
		},
		"httproute to the name of our gateway in another namespace": {
			candidate: candidate(gkHTTPRoute, "default", nil, route(toNamespace("apps", "gw"))),
			exp:       NotWatched,
		},
		"httproute to a parent with the gateway group and kind": {
			candidate: candidate(gkHTTPRoute, "default", nil, route(toGroupKind(gatewayv1.GroupName, "Gateway", "gw"))),
			exp:       Watched,
		},
		"httproute to a service parent": {
			candidate: candidate(gkHTTPRoute, "default", nil, route(toGroupKind("", "Service", "gw"))),
			exp:       NotWatched,
		},
		"httproute to a parent of another kind": {
			candidate: candidate(gkHTTPRoute, "default", nil, route(toGroupKind(gatewayv1.GroupName, "ListenerSet", "gw"))),
			exp:       NotWatched,
		},
		"httproute to a parent of another group": {
			candidate: candidate(gkHTTPRoute, "default", nil, route(toGroupKind("example.com", "Gateway", "gw"))),
			exp:       NotWatched,
		},
		"httproute to a service parent and to our gateway": {
			candidate: candidate(gkHTTPRoute, "default", nil, route(toGroupKind("", "Service", "gw"), to("gw"))),
			exp:       Watched,
		},
		"httproute outside the watched namespace": {
			cfg:       watchNamespace,
			candidate: candidate(gkHTTPRoute, "default", nil, route(to("gw"))),
			exp:       NotWatched,
		},
		"httproute without the gateway API": {
			cfg:       noGateway,
			candidate: candidate(gkHTTPRoute, "default", nil, route(to("gw"))),
			exp:       NotWatched,
		},

		"tlsroute to our gateway": {
			candidate: candidate(gkTLSRoute, "default", nil, route(to("gw"))),
			exp:       Watched,
		},
		"tlsroute to an unknown gateway": {
			candidate: candidate(gkTLSRoute, "default", nil, route(to("missing"))),
			exp:       NotWatched,
		},
		"tlsroute moved off our gateway": {
			candidate: candidate(gkTLSRoute, "default", route(to("gw")), route(to("gw-other"))),
			exp:       Watched,
		},
		"deleted tlsroute to our gateway": {
			candidate: candidate(gkTLSRoute, "default", route(to("gw")), nil),
			exp:       Watched,
		},
		"tlsroute with the v1alpha2 API": {
			cfg:       tlsRouteA2,
			candidate: candidate(gkTLSRoute, "default", nil, route(to("gw"))),
			exp:       Watched,
		},
		"tlsroute without the tlsroute API": {
			cfg:       noTLSRoute,
			candidate: candidate(gkTLSRoute, "default", nil, route(to("gw"))),
			exp:       NotWatched,
		},
		"tlsroute without the gateway API": {
			cfg:       noGateway,
			candidate: candidate(gkTLSRoute, "default", nil, route(to("gw"))),
			exp:       NotWatched,
		},

		"tcproute to our gateway": {
			candidate: candidate(gkTCPRoute, "default", nil, route(to("gw"))),
			exp:       Watched,
		},
		"tcproute to an unknown gateway": {
			candidate: candidate(gkTCPRoute, "default", nil, route(to("missing"))),
			exp:       NotWatched,
		},
		"tcproute moved off our gateway": {
			candidate: candidate(gkTCPRoute, "default", route(to("gw")), route(to("gw-other"))),
			exp:       Watched,
		},
		"deleted tcproute to our gateway": {
			candidate: candidate(gkTCPRoute, "default", route(to("gw")), nil),
			exp:       Watched,
		},
		"tcproute without the tcproute API": {
			cfg:       noTCPRoute,
			candidate: candidate(gkTCPRoute, "default", nil, route(to("gw"))),
			exp:       NotWatched,
		},
		"tcproute with the v1 API": {
			cfg:       tcpRouteV1,
			candidate: candidate(gkTCPRoute, "default", nil, route(to("gw"))),
			exp:       Watched,
		},
		"tcproute without the gateway API": {
			cfg:       noGateway,
			candidate: candidate(gkTCPRoute, "default", nil, route(to("gw"))),
			exp:       NotWatched,
		},

		"referencegrant": {
			candidate: candidate(gkReferenceGrant, "default", nil, empty),
			exp:       WatchedIfUsed,
		},
		"deleted referencegrant": {
			candidate: candidate(gkReferenceGrant, "default", empty, nil),
			exp:       WatchedIfUsed,
		},
		"referencegrant outside the watched namespace": {
			cfg:       watchNamespace,
			candidate: candidate(gkReferenceGrant, "default", nil, empty),
			exp:       NotWatched,
		},
		"referencegrant without the gateway API": {
			cfg:       noGateway,
			candidate: candidate(gkReferenceGrant, "default", nil, empty),
			exp:       NotWatched,
		},

		"service": {
			candidate: candidate(gkService, "default", nil, empty),
			exp:       WatchedIfUsed,
		},
		"deleted service": {
			candidate: candidate(gkService, "default", empty, nil),
			exp:       WatchedIfUsed,
		},
		"service outside the watched namespace": {
			cfg:       watchNamespace,
			candidate: candidate(gkService, "default", nil, empty),
			exp:       NotWatched,
		},
		"secret": {
			candidate: candidate(gkSecret, "default", nil, empty),
			exp:       WatchedIfUsed,
		},
		"deleted secret": {
			candidate: candidate(gkSecret, "default", empty, nil),
			exp:       WatchedIfUsed,
		},
		"secret outside the watched namespace": {
			cfg:       watchNamespace,
			candidate: candidate(gkSecret, "default", nil, empty),
			exp:       NotWatched,
		},
		"configmap": {
			candidate: candidate(gkConfigMap, "default", nil, empty),
			exp:       WatchedIfUsed,
		},
		"deleted configmap": {
			candidate: candidate(gkConfigMap, "default", empty, nil),
			exp:       WatchedIfUsed,
		},
		"configmap outside the watched namespace": {
			cfg:       watchNamespace,
			candidate: candidate(gkConfigMap, "default", nil, empty),
			exp:       NotWatched,
		},

		"endpointslice": {
			candidate: candidate(gkEndpointSlice, "default", nil, empty),
			exp:       NotWatched,
		},
		"deleted endpointslice": {
			candidate: candidate(gkEndpointSlice, "default", empty, nil),
			exp:       NotWatched,
		},
		"pod": {
			candidate: candidate(gkPod, "default", nil, empty),
			exp:       NotWatched,
		},
		"deleted pod": {
			candidate: candidate(gkPod, "default", empty, nil),
			exp:       NotWatched,
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			cc := newTestWatcher(test.cfg)
			res, err := cc.Watched(context.Background(), test.candidate)
			require.NoError(t, err)
			assert.Equal(t, test.exp, res)
		})
	}
}

func TestWatchedCannotWrite(t *testing.T) {
	cc := newTestWatcher(nil)

	err := cc.watchFacade(context.Background()).createOrUpdate(ingressOfClass("n42"))

	assert.ErrorIs(t, err, errReadOnly)
	stored := &networking.IngressList{}
	require.NoError(t, cc.client.List(context.Background(), stored))
	assert.Empty(t, stored.Items)
}

func TestWatchedDoesNotRepeatCacheMessages(t *testing.T) {
	var logged []string
	log := funcr.New(func(_, args string) { logged = append(logged, args) }, funcr.Options{})
	cc := newTestWatcher(func(cfg *config.Config) { cfg.DisableIngressClassAPI = true })
	cc.log = log
	candidate := &Candidate{GroupKind: gkIngress, Namespace: "default", Name: "app", Object: jsonOf(t, ingressOfClass("n42"))}

	res, err := cc.Watched(logr.NewContext(context.Background(), log), candidate)

	require.NoError(t, err)
	assert.Equal(t, NotWatched, res)
	assert.Empty(t, logged)
}
