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
	"errors"
	"fmt"

	"github.com/go-logr/logr"
	api "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
	"github.com/n42-gateway/n42-gateway/pkg/converters"
	"github.com/n42-gateway/n42-gateway/pkg/converters/tracker"
	convtypes "github.com/n42-gateway/n42-gateway/pkg/converters/types"
	"github.com/n42-gateway/n42-gateway/pkg/haproxy"
	hatypes "github.com/n42-gateway/n42-gateway/pkg/haproxy/types"
	"github.com/n42-gateway/n42-gateway/pkg/utils"
)

type WatchResult int

const (
	NotWatched WatchResult = iota
	Watched
	WatchedIfUsed
)

type CheckResult struct {
	Used    bool
	Invalid *haproxy.ConfigCheckError       // nil if the configuration is valid or was not checked
	Sources func(backendID string) []string // e.g. "Ingress default/app"
}

type ConfigChecker struct {
	cfg      *config.Config
	client   client.Client
	check    haproxy.CheckFunc
	sslCerts *SSL
	fakeCrt  convtypes.CrtFile
	fakeCA   convtypes.CrtFile
	ipMode   hatypes.IPMode
	log      logr.Logger
}

func NewConfigChecker(ctx context.Context, cfg *config.Config, cli client.Client, check haproxy.CheckFunc) (*ConfigChecker, error) {
	// the controller would overwrite its own default certificate here, and write real keys in the build
	if cfg.Mode != config.ModeWebhook {
		return nil, errors.New("the config checker runs only in webhook mode")
	}
	sslCerts := CreateSSLCerts(cfg)
	fakeCrt, fakeCA, err := sslCerts.createFakeCertAndCA()
	if err != nil {
		return nil, fmt.Errorf("error generating self-signed fake certificate and certificate authority: %w", err)
	}
	return &ConfigChecker{
		cfg:      cfg,
		client:   cli,
		check:    check,
		sslCerts: sslCerts,
		fakeCrt:  fakeCrt,
		fakeCA:   fakeCA,
		ipMode:   buildIPMode(cfg),
		log:      logr.FromContextOrDiscard(ctx).WithName("config-checker"),
	}, nil
}

const (
	groupNetworking = "networking.k8s.io"
	groupGateway    = "gateway.networking.k8s.io"
)

// every request validates the stored objects again, so the cache messages would repeat on every request
func (cc *ConfigChecker) quietContext(ctx context.Context) context.Context {
	return logr.NewContext(ctx, cc.log.V(1))
}

func (cc *ConfigChecker) Watched(ctx context.Context, candidate *Candidate) (WatchResult, error) {
	if cc.cfg.WatchNamespace != "" && candidate.Namespace != "" && candidate.Namespace != cc.cfg.WatchNamespace {
		return NotWatched, nil
	}
	facade := cc.watchFacade(ctx)
	gk := candidate.GroupKind
	var watched bool
	var err error
	switch {
	case gk == schema.GroupKind{Group: groupNetworking, Kind: "Ingress"} && cc.cfg.WatchIngress:
		watched, err = oldOrNew(candidate, decodeAnd(facade.IsValidIngress))
	case gk == schema.GroupKind{Group: groupNetworking, Kind: "IngressClass"} && cc.cfg.WatchIngress && !cc.cfg.DisableIngressClassAPI:
		watched, err = oldOrNew(candidate, decodeAnd(facade.IsValidIngressClass))
	case gk == schema.GroupKind{Group: groupGateway, Kind: "Gateway"} && cc.cfg.HasGateway:
		watched, err = oldOrNew(candidate, decodeAnd(facade.IsValidGateway))
	case gk == schema.GroupKind{Group: groupGateway, Kind: "GatewayClass"} && cc.cfg.HasGateway:
		watched, err = oldOrNew(candidate, decodeAnd(facade.IsValidGatewayClass))
	case cc.isRouteKind(gk):
		watched, err = oldOrNew(candidate, func(data []byte) (bool, error) {
			return cc.hasOurParent(facade, candidate.Namespace, data)
		})
	case gk == schema.GroupKind{Group: groupGateway, Kind: "ReferenceGrant"} && cc.cfg.HasGateway:
		return WatchedIfUsed, nil
	case gk == schema.GroupKind{Kind: "Service"}, gk == schema.GroupKind{Kind: "Secret"}, gk == schema.GroupKind{Kind: "ConfigMap"}:
		return WatchedIfUsed, nil
	}
	if err != nil {
		return NotWatched, fmt.Errorf("error checking if %s is watched: %w", candidate, err)
	}
	if watched {
		return Watched, nil
	}
	return NotWatched, nil
}

// security: a request must never cause a write, also not through the facade that only answers this question
func (cc *ConfigChecker) watchFacade(ctx context.Context) *c {
	readOnly := newOverlayClient(cc.client, cc.cfg.Scheme, nil)
	return createCacheFacade(cc.quietContext(ctx), readOnly, cc.cfg, tracker.NewTracker(), cc.sslCerts, &convtypes.DynamicConfig{})
}

func (cc *ConfigChecker) isRouteKind(gk schema.GroupKind) bool {
	if gk.Group != groupGateway || !cc.cfg.HasGateway {
		return false
	}
	switch gk.Kind {
	case "HTTPRoute":
		return true
	case "TLSRoute":
		return cc.cfg.HasTLSRouteA2 || cc.cfg.HasTLSRouteV1
	case "TCPRoute":
		return cc.cfg.HasTCPRouteA2 || cc.cfg.HasTCPRouteV1
	}
	return false
}

func (cc *ConfigChecker) hasOurParent(facade *c, namespace string, data []byte) (bool, error) {
	var route struct {
		Spec struct {
			ParentRefs []gatewayv1.ParentReference `json:"parentRefs"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(data, &route); err != nil {
		return false, err
	}
	gateways, err := facade.GetGatewayList()
	if err != nil {
		return false, err
	}
	for _, ref := range route.Spec.ParentRefs {
		if (ref.Group != nil && string(*ref.Group) != groupGateway) || (ref.Kind != nil && string(*ref.Kind) != "Gateway") {
			continue
		}
		ns := namespace
		if ref.Namespace != nil {
			ns = string(*ref.Namespace)
		}
		for _, gw := range gateways {
			if gw.Namespace == ns && gw.Name == string(ref.Name) {
				return true, nil
			}
		}
	}
	return false, nil
}

func oldOrNew(candidate *Candidate, valid func(data []byte) (bool, error)) (bool, error) {
	for _, data := range [][]byte{candidate.OldObject, candidate.Object} {
		if len(data) == 0 {
			continue
		}
		ok, err := valid(data)
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

func decodeAnd[T any](valid func(*T) bool) func(data []byte) (bool, error) {
	return func(data []byte) (bool, error) {
		obj := new(T)
		if err := json.Unmarshal(data, obj); err != nil {
			return false, err
		}
		return valid(obj), nil
	}
}

// not safe for concurrent use: every call renders config into the same directory
func (cc *ConfigChecker) Check(ctx context.Context, candidate *Candidate, onlyIfUsed bool) (*CheckResult, error) {
	overlay := newOverlayClient(cc.client, cc.cfg.Scheme, candidate)
	trk := tracker.NewTracker()
	dynConfig := &convtypes.DynamicConfig{StaticCrossNamespaceSecrets: cc.cfg.AllowCrossNamespace}
	facade := createCacheFacade(cc.quietContext(ctx), overlay, cc.cfg, trk, cc.sslCerts, dynConfig)
	instanceOptions := buildInstanceOptions(ctx, cc.cfg, cc.ipMode, nil, nil, nil, nil)
	// every check has a new instance, which never removes the files that an earlier one rotated
	instanceOptions.MaxOldConfigFiles = 0
	logger := quietLogger{log: cc.log}
	instance := haproxy.CreateInstance(logger, instanceOptions)
	if err := instance.ParseTemplates(); err != nil {
		return nil, fmt.Errorf("error parsing templates: %w", err)
	}
	changed := &convtypes.ChangedObjects{NeedFullSync: true, Links: convtypes.TrackingLinks{}}
	var err error
	if changed.GlobalConfigMapDataNew, err = cc.configMapData(ctx, overlay, cc.cfg.ConfigMapName); err != nil {
		return nil, err
	}
	if changed.TCPConfigMapDataNew, err = cc.configMapData(ctx, overlay, cc.cfg.TCPConfigMapName); err != nil {
		return nil, err
	}
	converterOptions := buildConverterOptions(cc.cfg, instanceOptions, logger, facade, trk, dynConfig, cc.fakeCrt, cc.fakeCA)
	// a check runs one full sync on a new tracker, so no partial sync reads these links
	converterOptions.TrackRouteBackends = true
	if err := converters.NewConverter(utils.NewTimer(nil), instance.Config(), changed, converterOptions).Sync(); err != nil {
		return nil, fmt.Errorf("error building the configuration: %w", err)
	}
	result := &CheckResult{Used: overlay.read, Sources: backendSources(trk)}
	if onlyIfUsed && !result.Used {
		return result, nil
	}
	if err := instance.CheckConfig(ctx, cc.check); err != nil && !errors.As(err, &result.Invalid) {
		return nil, err
	}
	return result, nil
}

func (cc *ConfigChecker) configMapData(ctx context.Context, cli client.Client, name string) (map[string]string, error) {
	if name == "" {
		return nil, nil
	}
	ns, n, err := cache.SplitMetaNamespaceKey(name)
	if err != nil {
		return nil, fmt.Errorf("error reading ConfigMap %s: %w", name, err)
	}
	// the controller never sees a ConfigMap outside the watched namespace, and the cache fails to read one
	if cc.cfg.WatchNamespace != "" && ns != cc.cfg.WatchNamespace {
		return nil, nil
	}
	cm := api.ConfigMap{}
	if err := cli.Get(ctx, client.ObjectKey{Namespace: ns, Name: n}, &cm); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("error reading ConfigMap %s: %w", name, err)
	}
	return cm.Data, nil
}

func backendSources(trk convtypes.Tracker) func(string) []string {
	return func(backendID string) []string {
		var sources []string
		for _, ref := range trk.GetLinks(convtypes.ResourceHABackend, backendID) {
			switch ref.Context {
			case convtypes.ResourceIngress, convtypes.ResourceService, convtypes.ResourceGateway,
				convtypes.ResourceHTTPRoute, convtypes.ResourceTLSRoute, convtypes.ResourceTCPRoute:
				sources = append(sources, string(ref.Context)+" "+ref.UniqueName)
			}
		}
		return sources
	}
}

// each request rebuilds every object, so the converter and instance warnings would repeat on every request
type quietLogger struct {
	log logr.Logger
}

func (quietLogger) InfoV(int, string, ...interface{}) {}
func (quietLogger) Info(string, ...interface{})       {}
func (quietLogger) Warn(string, ...interface{})       {}
func (l quietLogger) Error(msg string, args ...interface{}) {
	if len(args) > 0 {
		msg = fmt.Sprintf(msg, args...)
	}
	l.log.V(1).Info(msg)
}
func (l quietLogger) Fatal(msg string, args ...interface{}) {
	if len(args) > 0 {
		msg = fmt.Sprintf(msg, args...)
	}
	l.log.Error(nil, msg)
}
