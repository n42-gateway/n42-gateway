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
	"fmt"

	"github.com/go-logr/logr"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
	"github.com/n42-gateway/n42-gateway/pkg/converters/tracker"
	convtypes "github.com/n42-gateway/n42-gateway/pkg/converters/types"
)

type WatchResult int

const (
	NotWatched WatchResult = iota
	Watched
	WatchedIfUsed
)

type ConfigChecker struct {
	cfg      *config.Config
	client   client.Client
	sslCerts *SSL
	log      logr.Logger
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
