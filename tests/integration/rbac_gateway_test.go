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

package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
	"github.com/n42-gateway/n42-gateway/tests/framework"
	"github.com/n42-gateway/n42-gateway/tests/framework/options"
)

// TestIntegrationRBACGateway checks which Gateway API resources a restricted
// controller serves and updates status on.
func TestIntegrationRBACGateway(t *testing.T) {
	ctx := context.Background()

	clusterRules := append(append(framework.IngressReadRules(), framework.GatewayReadRules()...), framework.ClusterScopedRules()...)
	namespacedRules := append(framework.IngressReadRules(), framework.GatewayReadRules()...)
	controllerNamespace := "default"

	crds := options.CRDs("gateway-api-v151-v1-experimental")
	inNamespace := func(ns string) options.Object {
		return options.CustomObject(func(o client.Object) { o.SetNamespace(ns) })
	}
	watch := func(list string) options.Framework {
		return options.OptOverride(func(o *config.Options) { o.WatchNamespaces = list })
	}

	type gatewayFramework interface {
		Client() client.WithWatch
		CreateHTTPServer(ctx context.Context, t *testing.T, serverName string, o ...options.Server) int32
		CreateService(ctx context.Context, t *testing.T, serverPort int32, o ...options.Object) *corev1.Service
		CreateGatewayV1(ctx context.Context, t *testing.T, gc *gatewayv1.GatewayClass, o ...options.Object) *gatewayv1.Gateway
		CreateHTTPRouteV1(ctx context.Context, t *testing.T, gw *gatewayv1.Gateway, svc *corev1.Service, o ...options.Object) (*gatewayv1.HTTPRoute, string)
	}

	serve := func(t *testing.T, f gatewayFramework, gc *gatewayv1.GatewayClass, ns string) (*gatewayv1.Gateway, *gatewayv1.HTTPRoute, string) {
		port := f.CreateHTTPServer(ctx, t, "gw-"+ns)
		svc := f.CreateService(ctx, t, port, inNamespace(ns))
		gw := f.CreateGatewayV1(ctx, t, gc, inNamespace(ns))
		route, hostname := f.CreateHTTPRouteV1(ctx, t, gw, svc, inNamespace(ns))
		return gw, route, hostname
	}

	condition := func(conditions []metav1.Condition, conditionType string) metav1.ConditionStatus {
		if c := meta.FindStatusCondition(conditions, conditionType); c != nil {
			return c.Status
		}
		return ""
	}
	requireGatewayAccepted := func(t *testing.T, f gatewayFramework, gw *gatewayv1.Gateway) {
		require.EventuallyWithT(t, func(collect *assert.CollectT) {
			obj := gatewayv1.Gateway{}
			if !assert.NoError(collect, f.Client().Get(ctx, client.ObjectKeyFromObject(gw), &obj)) {
				return
			}
			assert.Equal(collect, metav1.ConditionTrue, condition(obj.Status.Conditions, string(gatewayv1.GatewayConditionAccepted)))
		}, framework.CommonTimeout, framework.CommonInterval)
	}
	routeParentConditions := func(t *testing.T, f gatewayFramework, route client.Object) [][]metav1.Condition {
		require.NoError(t, f.Client().Get(ctx, client.ObjectKeyFromObject(route), route))
		var parents []gatewayv1.RouteParentStatus
		switch r := route.(type) {
		case *gatewayv1.HTTPRoute:
			parents = r.Status.Parents
		case *gatewayv1.TLSRoute:
			parents = r.Status.Parents
		case *gatewayv1alpha2.TCPRoute:
			parents = r.Status.Parents
		}
		var conditions [][]metav1.Condition
		for _, p := range parents {
			conditions = append(conditions, p.Conditions)
		}
		return conditions
	}
	requireRouteAccepted := func(t *testing.T, f gatewayFramework, route client.Object) {
		require.EventuallyWithT(t, func(collect *assert.CollectT) {
			parents := routeParentConditions(t, f, route)
			if assert.Len(collect, parents, 1) {
				assert.Equal(collect, metav1.ConditionTrue, condition(parents[0], string(gatewayv1.RouteConditionAccepted)))
			}
		}, framework.CommonTimeout, framework.CommonInterval)
	}
	requireGatewayClassAccepted := func(t *testing.T, f gatewayFramework, gc *gatewayv1.GatewayClass) {
		require.EventuallyWithT(t, func(collect *assert.CollectT) {
			obj := gatewayv1.GatewayClass{}
			if !assert.NoError(collect, f.Client().Get(ctx, client.ObjectKeyFromObject(gc), &obj)) {
				return
			}
			assert.Equal(collect, metav1.ConditionTrue, condition(obj.Status.Conditions, string(gatewayv1.GatewayClassConditionStatusAccepted)))
		}, framework.CommonTimeout, framework.CommonInterval)
	}
	createGrant := func(t *testing.T, f gatewayFramework, ns string, serviceName string) {
		grant := gatewayv1.ReferenceGrant{}
		grant.Namespace = ns
		grant.Name = framework.RandomName("grant")
		grant.Spec.From = []gatewayv1.ReferenceGrantFrom{{Group: gatewayv1.GroupName, Kind: "HTTPRoute", Namespace: "team-a"}}
		grant.Spec.To = []gatewayv1.ReferenceGrantTo{{Group: "", Kind: "Service", Name: ptr.To(gatewayv1.ObjectName(serviceName))}}
		require.NoError(t, f.Client().Create(ctx, &grant))
		t.Cleanup(func() { assert.NoError(t, client.IgnoreNotFound(f.Client().Delete(ctx, &grant))) })
	}
	backendIn := func(routeNs, backendNs string) options.Object {
		return options.CustomObject(func(o client.Object) {
			o.SetNamespace(routeNs)
			ns := gatewayv1.Namespace(backendNs)
			o.(*gatewayv1.HTTPRoute).Spec.Rules[0].BackendRefs[0].Namespace = &ns
		})
	}

	t.Run("cluster role serves every namespace", func(t *testing.T) {
		user := "gw-cluster"
		f := framework.NewFramework(ctx, t, crds, options.ControllerUser(user))
		f.GrantClusterRole(ctx, t, user, clusterRules)
		f.CreateNamespace(ctx, t, "team-a")
		f.CreateNamespace(ctx, t, "team-c")
		f.StartController(ctx, t)
		gc := f.CreateGatewayClassV1(ctx, t)

		gwA, routeA, hostA := serve(t, f, gc, "team-a")
		gwC, routeC, hostC := serve(t, f, gc, "team-c")
		f.Request(ctx, t, http.MethodGet, hostA, "/", options.ExpectResponseCode(http.StatusOK))
		f.Request(ctx, t, http.MethodGet, hostC, "/", options.ExpectResponseCode(http.StatusOK))
		requireGatewayClassAccepted(t, f, gc)
		requireGatewayAccepted(t, f, gwA)
		requireGatewayAccepted(t, f, gwC)
		requireRouteAccepted(t, f, routeA)
		requireRouteAccepted(t, f, routeC)
	})

	t.Run("namespaced roles serve only listed namespaces", func(t *testing.T) {
		user := "gw-namespaced"
		f := framework.NewFramework(ctx, t, crds, options.ControllerUser(user), watch("team-a,team-b,team-c"))
		// labeled for the allowedRoutes selector below, before GrantNamespace creates it
		f.CreateNamespaceLabels(ctx, t, "team-b", map[string]string{"gateway-routes": "allowed"})
		f.CreateNamespace(ctx, t, "team-c")
		f.GrantClusterRole(ctx, t, user, framework.ClusterScopedRules())
		for _, ns := range []string{"team-a", "team-b", controllerNamespace} {
			f.GrantNamespace(ctx, t, user, ns, namespacedRules)
		}

		// team-c has no Role
		cfg, err := f.CreateConfig(ctx, t)
		require.NoError(t, err)
		assert.Equal(t, []string{"team-a", "team-b"}, cfg.WatchNamespaces)

		f.StartController(ctx, t)
		gc := f.CreateGatewayClassV1(ctx, t)
		requireGatewayClassAccepted(t, f, gc)

		t.Run("HTTPRoute in a listed namespace", func(t *testing.T) {
			gw, route, host := serve(t, f, gc, "team-a")
			f.Request(ctx, t, http.MethodGet, host, "/", options.ExpectResponseCode(http.StatusOK))
			requireGatewayAccepted(t, f, gw)
			requireRouteAccepted(t, f, route)
		})

		t.Run("HTTPRoute in a namespace without Role", func(t *testing.T) {
			_, route, host := serve(t, f, gc, "team-c")
			// a route created afterwards being served proves the controller has reconciled past team-c's
			_, _, hostA := serve(t, f, gc, "team-a")
			f.Request(ctx, t, http.MethodGet, hostA, "/", options.ExpectResponseCode(http.StatusOK))
			f.Request(ctx, t, http.MethodGet, host, "/", options.ExpectResponseCode(http.StatusNotFound))
			assert.Empty(t, routeParentConditions(t, f, route), "the controller must not update status in a namespace it doesn't watch")
		})

		t.Run("HTTPRoute attached to a Gateway in another listed namespace", func(t *testing.T) {
			// the Gateway selects route namespaces by label, which reads the Namespace
			port := f.CreateHTTPServer(ctx, t, "gw-selector")
			gw := f.CreateGatewayV1(ctx, t, gc, options.CustomObject(func(o client.Object) {
				o.SetNamespace("team-a")
				o.(*gatewayv1.Gateway).Spec.Listeners[0].AllowedRoutes = &gatewayv1.AllowedRoutes{
					Namespaces: &gatewayv1.RouteNamespaces{
						From:     ptr.To(gatewayv1.NamespacesFromSelector),
						Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"gateway-routes": "allowed"}},
					},
				}
			}))
			svc := f.CreateService(ctx, t, port, inNamespace("team-b"))
			route, host := f.CreateHTTPRouteV1(ctx, t, gw, svc, options.CustomObject(func(o client.Object) {
				o.SetNamespace("team-b")
				ns := gatewayv1.Namespace("team-a")
				o.(*gatewayv1.HTTPRoute).Spec.ParentRefs[0].Namespace = &ns
			}))
			f.Request(ctx, t, http.MethodGet, host, "/", options.ExpectResponseCode(http.StatusOK))
			requireRouteAccepted(t, f, route)
		})

		t.Run("HTTPS listener with a certificate in the Gateway namespace", func(t *testing.T) {
			ca, cakey := framework.CreateCA(t, framework.CertificateIssuerCN)
			crt, key := framework.CreateCertificate(t, ca, cakey, "gw-https.local")
			secret := f.CreateSecretTLS(ctx, t, crt, key, inNamespace("team-a"))
			port := f.CreateHTTPServer(ctx, t, "gw-https")
			svc := f.CreateService(ctx, t, port, inNamespace("team-a"))
			certs := []gatewayv1.SecretObjectReference{{Name: gatewayv1.ObjectName(secret.Name)}}
			gw := f.CreateGatewayV1(ctx, t, gc, inNamespace("team-a"),
				options.Listener("https", gatewayv1.HTTPSProtocolType, framework.TestPortHTTPS, certs))
			route, host := f.CreateHTTPRouteV1(ctx, t, gw, svc, inNamespace("team-a"), options.CustomHostName("gw-https.local"))
			res := f.Request(ctx, t, http.MethodGet, host, "/", options.TLSRequest(), options.TLSSkipVerify(),
				options.ExpectResponseCode(http.StatusOK))
			assert.Equal(t, "https", res.EchoResponse.ReqHeaders["x-forwarded-proto"])
			requireGatewayAccepted(t, f, gw)
			requireRouteAccepted(t, f, route)
		})

		t.Run("TLSRoute in a listed namespace", func(t *testing.T) {
			ca, cakey := framework.CreateCA(t, framework.CertificateIssuerCN)
			crt, key := framework.CreateCertificate(t, ca, cakey, "gw-tls.local")
			secret := f.CreateSecretTLS(ctx, t, crt, key, inNamespace("team-a"))
			tcpPort := f.CreateTCPServer(ctx, t)
			svc := f.CreateService(ctx, t, tcpPort, inNamespace("team-a"))
			certs := []gatewayv1.SecretObjectReference{{Name: gatewayv1.ObjectName(secret.Name)}}
			listenerPort := framework.RandomPort()
			gw := f.CreateGatewayV1(ctx, t, gc, inNamespace("team-a"),
				options.Listener("tls", gatewayv1.TLSProtocolType, listenerPort, certs))
			route := f.CreateTLSRouteV1(ctx, t, gw, svc, inNamespace("team-a"), options.CustomHostName("gw-tls.local"))
			assert.Equal(t, "ping", f.TCPRequest(ctx, t, listenerPort, "ping", options.TLSRequest(), options.SNI("gw-tls.local")))
			requireRouteAccepted(t, f, route)
		})

		t.Run("TCPRoute in a listed namespace", func(t *testing.T) {
			tcpPort := f.CreateTCPServer(ctx, t)
			svc := f.CreateService(ctx, t, tcpPort, inNamespace("team-a"))
			listenerPort := framework.RandomPort()
			gw := f.CreateGatewayV1(ctx, t, gc, inNamespace("team-a"),
				options.Listener("tcp", gatewayv1.TCPProtocolType, listenerPort, nil))
			route := f.CreateTCPRouteA2(ctx, t, gw, svc, inNamespace("team-a"))
			assert.Equal(t, "ping", f.TCPRequest(ctx, t, listenerPort, "ping"))
			requireRouteAccepted(t, f, route)
		})
	})

	t.Run("cross-namespace backendRefs in list mode", func(t *testing.T) {
		user := "gw-cross"
		// a ClusterRole, so only --watch-namespaces limits what the controller reads
		f := framework.NewFramework(ctx, t, crds, options.ControllerUser(user), watch("team-a,team-b"))
		f.GrantClusterRole(ctx, t, user, clusterRules)
		for _, ns := range []string{"team-a", "team-b", "team-c"} {
			f.CreateNamespace(ctx, t, ns)
		}
		f.StartController(ctx, t)
		gc := f.CreateGatewayClassV1(ctx, t)
		gw := f.CreateGatewayV1(ctx, t, gc, inNamespace("team-a"))
		port := f.CreateHTTPServer(ctx, t, "gw-cross")

		t.Run("into a listed namespace with a ReferenceGrant", func(t *testing.T) {
			svc := f.CreateService(ctx, t, port, inNamespace("team-b"))
			createGrant(t, f, "team-b", svc.Name)
			_, host := f.CreateHTTPRouteV1(ctx, t, gw, svc, backendIn("team-a", "team-b"))
			f.Request(ctx, t, http.MethodGet, host, "/", options.ExpectResponseCode(http.StatusOK))
		})

		t.Run("into a listed namespace without a ReferenceGrant", func(t *testing.T) {
			svc := f.CreateService(ctx, t, port, inNamespace("team-b"))
			_, host := f.CreateHTTPRouteV1(ctx, t, gw, svc, backendIn("team-a", "team-b"))
			f.Request(ctx, t, http.MethodGet, host, "/", options.ExpectResponseCode(http.StatusInternalServerError))
		})

		t.Run("into a namespace that is not listed, even with a ReferenceGrant", func(t *testing.T) {
			svc := f.CreateService(ctx, t, port, inNamespace("team-c"))
			createGrant(t, f, "team-c", svc.Name)
			_, host := f.CreateHTTPRouteV1(ctx, t, gw, svc, backendIn("team-a", "team-c"))
			f.Request(ctx, t, http.MethodGet, host, "/", options.ExpectResponseCode(http.StatusInternalServerError))
		})

		t.Run("into the controller namespace, not listed, even with a ReferenceGrant", func(t *testing.T) {
			// ReferenceGrants are only read from listed namespaces
			svc := f.CreateService(ctx, t, port, inNamespace(controllerNamespace))
			createGrant(t, f, controllerNamespace, svc.Name)
			_, host := f.CreateHTTPRouteV1(ctx, t, gw, svc, backendIn("team-a", controllerNamespace))
			f.Request(ctx, t, http.MethodGet, host, "/", options.ExpectResponseCode(http.StatusInternalServerError))
		})
	})

	t.Run("cross-namespace backendRef into the listed controller namespace", func(t *testing.T) {
		user := "gw-cross-controller"
		f := framework.NewFramework(ctx, t, crds, options.ControllerUser(user), watch("team-a,"+controllerNamespace))
		f.GrantClusterRole(ctx, t, user, clusterRules)
		f.CreateNamespace(ctx, t, "team-a")
		f.StartController(ctx, t)
		gc := f.CreateGatewayClassV1(ctx, t)
		gw := f.CreateGatewayV1(ctx, t, gc, inNamespace("team-a"))
		port := f.CreateHTTPServer(ctx, t, "gw-cross-controller")
		svc := f.CreateService(ctx, t, port, inNamespace(controllerNamespace))
		createGrant(t, f, controllerNamespace, svc.Name)
		_, host := f.CreateHTTPRouteV1(ctx, t, gw, svc, backendIn("team-a", controllerNamespace))
		f.Request(ctx, t, http.MethodGet, host, "/", options.ExpectResponseCode(http.StatusOK))
	})
}
