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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
	ingtypes "github.com/n42-gateway/n42-gateway/pkg/converters/ingress/types"
	"github.com/n42-gateway/n42-gateway/tests/framework"
	"github.com/n42-gateway/n42-gateway/tests/framework/options"
)

// TestIntegrationRBACStartup runs the startup RBAC check as a restricted
// user. haproxy is not started.
func TestIntegrationRBACStartup(t *testing.T) {
	ctx := context.Background()

	f := framework.NewFramework(ctx, t)
	for _, ns := range []string{"team-a", "team-b", "team-c"} {
		f.CreateNamespace(ctx, t, ns)
	}
	rules := framework.IngressReadRules()
	controllerNamespace := "default"
	clusterScopedRules := framework.ClusterScopedRules()

	// OptOverride keeps only its last callback, so watchWith combines them
	watchWith := func(list string, override func(o *config.Options)) options.Framework {
		return options.OptOverride(func(o *config.Options) {
			o.WatchNamespaces = list
			override(o)
		})
	}
	watch := func(list string) options.Framework {
		return watchWith(list, func(o *config.Options) {})
	}
	grantNamespaces := func(t *testing.T, user string, rules []rbacv1.PolicyRule, namespaces ...string) {
		f.GrantClusterRole(ctx, t, user, clusterScopedRules)
		for _, ns := range namespaces {
			f.GrantNamespace(ctx, t, user, ns, rules)
		}
	}

	t.Run("all namespaces with roles only exits", func(t *testing.T) {
		user := "rbac-roles-only"
		grantNamespaces(t, user, rules, "team-a", "team-b", controllerNamespace)

		_, err := f.CreateConfig(ctx, t, options.ControllerUser(user))
		require.ErrorContains(t, err, "configured to watch all namespaces, but cannot list/watch ingresses, services, endpointslices, secrets, pods, configmaps cluster-wide")
	})

	t.Run("cluster-scoped kinds denied exits", func(t *testing.T) {
		user := "rbac-no-cluster-scoped"
		for _, ns := range []string{"team-a", controllerNamespace} {
			f.GrantNamespace(ctx, t, user, ns, rules)
		}

		_, err := f.CreateConfig(ctx, t, options.ControllerUser(user), watch("team-a"))
		require.EqualError(t, err, "cannot list/watch ingressclasses. These are cluster-scoped: grant them with a ClusterRole and restart")
	})

	// TestCheckRBAC covers the messages of the cases below

	t.Run("list with cluster role watches the list", func(t *testing.T) {
		user := "rbac-cluster-list"
		f.GrantClusterRole(ctx, t, user, rules)

		cfg, err := f.CreateConfig(ctx, t, options.ControllerUser(user), watch("team-a,team-b"))
		require.NoError(t, err)
		assert.Equal(t, []string{"team-a", "team-b"}, cfg.WatchNamespaces)
	})

	t.Run("namespace without role", func(t *testing.T) {
		user := "rbac-missing-ns"
		grantNamespaces(t, user, rules, "team-a", "team-b", controllerNamespace)

		cfg, err := f.CreateConfig(ctx, t, options.ControllerUser(user), watch("team-a,team-b,team-c"))
		require.NoError(t, err)
		assert.Equal(t, []string{"team-a", "team-b"}, cfg.WatchNamespaces)
	})

	t.Run("namespace missing secrets", func(t *testing.T) {
		user := "rbac-no-secrets"
		grantNamespaces(t, user, rules, "team-a", controllerNamespace)
		grantNamespaces(t, user, withoutResource(rules, "secrets"), "team-c")

		cfg, err := f.CreateConfig(ctx, t, options.ControllerUser(user), watch("team-a,team-c"))
		require.NoError(t, err)
		assert.Equal(t, []string{"team-a"}, cfg.WatchNamespaces)
	})

	t.Run("no listed namespace with role exits", func(t *testing.T) {
		user := "rbac-no-listed-ns"
		grantNamespaces(t, user, rules, "team-a", controllerNamespace)

		_, err := f.CreateConfig(ctx, t, options.ControllerUser(user), watch("team-c"))
		require.EqualError(t, err, "none of the namespaces in --watch-namespaces can be watched")
	})

	t.Run("access granted while the check retries", func(t *testing.T) {
		user := "rbac-retry"
		grantNamespaces(t, user, rules, "team-a", controllerNamespace)

		type result struct {
			cfg *config.Config
			err error
		}
		done := make(chan result, 1)
		go func() {
			cfg, err := f.CreateConfig(ctx, t, options.ControllerUser(user), watchWith("team-a,team-b", func(o *config.Options) {
				o.RBACCheckTimeout = 30 * time.Second
			}))
			done <- result{cfg, err}
		}()
		// lets the first check run without access to team-b
		time.Sleep(time.Second)
		f.GrantNamespace(ctx, t, user, "team-b", rules)

		res := <-done
		require.NoError(t, res.err)
		assert.Equal(t, []string{"team-a", "team-b"}, res.cfg.WatchNamespaces)
	})

	t.Run("deprecated flag", func(t *testing.T) {
		user := "rbac-deprecated"
		grantNamespaces(t, user, rules, "team-a", controllerNamespace)

		cfg, err := f.CreateConfig(ctx, t, options.ControllerUser(user),
			options.OptOverride(func(o *config.Options) { o.WatchNamespace = "team-a" }))
		require.NoError(t, err)
		assert.Equal(t, []string{"team-a"}, cfg.WatchNamespaces)
	})

	t.Run("both flags with the same namespace", func(t *testing.T) {
		cfg, err := f.CreateConfig(ctx, t, watchWith("team-a", func(o *config.Options) { o.WatchNamespace = "team-a" }))
		require.NoError(t, err)
		assert.Equal(t, []string{"team-a"}, cfg.WatchNamespaces)
	})

	t.Run("both flags with different namespaces", func(t *testing.T) {
		cfg, err := f.CreateConfig(ctx, t, watchWith("team-a", func(o *config.Options) { o.WatchNamespace = "team-b" }))
		require.NoError(t, err)
		assert.Equal(t, []string{"team-a", "team-b"}, cfg.WatchNamespaces)
	})

	t.Run("configmap of the command line in another namespace", func(t *testing.T) {
		user := "rbac-configmap-ns"
		grantNamespaces(t, user, rules, "team-a", controllerNamespace)
		f.GrantNamespace(ctx, t, user, "team-c", []rbacv1.PolicyRule{
			{APIGroups: []string{""}, Resources: []string{"configmaps"}, Verbs: []string{"list", "watch"}},
		})
		tcpConfigMap := func(o *config.Options) { o.TCPConfigMapName = "team-c/tcp-services" }

		cfg, err := f.CreateConfig(ctx, t, options.ControllerUser(user), watchWith("team-a", tcpConfigMap))
		require.NoError(t, err)
		assert.Equal(t, []string{controllerNamespace, "team-c"}, cfg.ConfigMapNamespaces)
	})

	t.Run("configmap of the command line without access exits", func(t *testing.T) {
		user := "rbac-configmap-denied"
		grantNamespaces(t, user, rules, "team-a", controllerNamespace)
		tcpConfigMap := func(o *config.Options) { o.TCPConfigMapName = "team-c/tcp-services" }

		_, err := f.CreateConfig(ctx, t, options.ControllerUser(user), watchWith("team-a", tcpConfigMap))
		require.EqualError(t, err, "cannot list/watch configmaps in namespace team-c, where a ConfigMap named on the command line is. Grant them with a Role in team-c and restart")
	})

	t.Run("secret of the command line outside the list exits", func(t *testing.T) {
		user := "rbac-secret-not-listed"
		grantNamespaces(t, user, rules, "team-a", controllerNamespace)
		defaultCert := func(o *config.Options) { o.DefSSLCertificate = "team-c/wildcard" }

		_, err := f.CreateConfig(ctx, t, options.ControllerUser(user), watchWith("team-a", defaultCert))
		require.ErrorContains(t, err, "cannot read Secret 'team-c/wildcard' of --default-ssl-certificate: namespace team-c is not listed in --watch-namespaces")
	})

	t.Run("secret of the command line in a listed namespace without access exits", func(t *testing.T) {
		user := "rbac-secret-denied"
		grantNamespaces(t, user, rules, "team-a", controllerNamespace)
		defaultCert := func(o *config.Options) { o.DefSSLCertificate = "team-c/wildcard" }

		_, err := f.CreateConfig(ctx, t, options.ControllerUser(user), watchWith("team-a,team-c", defaultCert))
		require.ErrorContains(t, err, "cannot read Secret 'team-c/wildcard' of --default-ssl-certificate: namespace team-c is listed in --watch-namespaces, but the controller has no access to it")
	})

	t.Run("secret of the command line in the controller namespace", func(t *testing.T) {
		user := "rbac-secret-controller-ns"
		grantNamespaces(t, user, rules, "team-a", controllerNamespace)
		defaultCert := func(o *config.Options) { o.DefSSLCertificate = controllerNamespace + "/wildcard" }

		_, err := f.CreateConfig(ctx, t, options.ControllerUser(user), watchWith("team-a", defaultCert))
		require.NoError(t, err)
	})

	t.Run("controller namespace denied", func(t *testing.T) {
		user := "rbac-no-controller-ns"
		grantNamespaces(t, user, rules, "team-a")

		_, err := f.CreateConfig(ctx, t, options.ControllerUser(user), watch("team-a"))
		require.Error(t, err)
		assert.True(t, strings.HasPrefix(err.Error(), "cannot list/watch configmaps"), err.Error())
		assert.Contains(t, err.Error(), "in the controller namespace default")
	})

	t.Run("gateway kinds only with CRDs", func(t *testing.T) {
		user := "rbac-no-gateway"
		f.GrantClusterRole(ctx, t, user, rules)

		_, err := f.CreateConfig(ctx, t, options.ControllerUser(user))
		require.NoError(t, err)
	})

	t.Run("gateway API", func(t *testing.T) {
		gw := framework.NewFramework(ctx, t, options.CRDs("gateway-api-v151-v1-standard"))
		gatewayRules := slices.Concat(rules, framework.GatewayReadRules())
		gwGrantNamespaces := func(t *testing.T, user string, rules []rbacv1.PolicyRule, namespaces ...string) {
			gw.GrantClusterRole(ctx, t, user, clusterScopedRules)
			for _, ns := range namespaces {
				gw.GrantNamespace(ctx, t, user, ns, rules)
			}
		}

		t.Run("cluster role without gateway kinds exits", func(t *testing.T) {
			user := "rbac-gateway-cluster"
			gw.GrantClusterRole(ctx, t, user, rules)
			gw.GrantClusterRole(ctx, t, user, clusterScopedRules)

			_, err := gw.CreateConfig(ctx, t, options.ControllerUser(user))
			require.ErrorContains(t, err, "configured to watch all namespaces, but cannot list/watch gateways, httproutes")
		})

		t.Run("cluster-scoped kinds denied exits", func(t *testing.T) {
			user := "rbac-gateway-no-cluster-scoped"
			for _, ns := range []string{"team-a", controllerNamespace} {
				gw.GrantNamespace(ctx, t, user, ns, gatewayRules)
			}

			_, err := gw.CreateConfig(ctx, t, options.ControllerUser(user), watch("team-a"))
			require.EqualError(t, err, "cannot list/watch ingressclasses, gatewayclasses, namespaces. These are cluster-scoped: grant them with a ClusterRole and restart")
		})

		t.Run("list with roles", func(t *testing.T) {
			user := "rbac-gateway-roles"
			gwGrantNamespaces(t, user, gatewayRules, "team-a", "team-b", controllerNamespace)

			cfg, err := gw.CreateConfig(ctx, t, options.ControllerUser(user), watch("team-a,team-b"))
			require.NoError(t, err)
			assert.Equal(t, []string{"team-a", "team-b"}, cfg.WatchNamespaces)
		})

		t.Run("namespace without gateway kinds", func(t *testing.T) {
			user := "rbac-gateway-missing-kinds"
			gwGrantNamespaces(t, user, gatewayRules, "team-a", controllerNamespace)
			gwGrantNamespaces(t, user, rules, "team-b")

			cfg, err := gw.CreateConfig(ctx, t, options.ControllerUser(user), watch("team-a,team-b"))
			require.NoError(t, err)
			assert.Equal(t, []string{"team-a"}, cfg.WatchNamespaces)
		})
	})
}

func withoutResource(rules []rbacv1.PolicyRule, resource string) []rbacv1.PolicyRule {
	var out []rbacv1.PolicyRule
	for _, rule := range rules {
		rule = *rule.DeepCopy()
		var resources []string
		for _, r := range rule.Resources {
			if r != resource {
				resources = append(resources, r)
			}
		}
		if len(resources) == 0 {
			continue
		}
		rule.Resources = resources
		out = append(out, rule)
	}
	return out
}

// TestIntegrationRBACServing checks which Ingresses a restricted controller serves.
func TestIntegrationRBACServing(t *testing.T) {
	ctx := context.Background()
	rules := framework.IngressReadRules()
	inNamespace := func(ns string) options.Object {
		return options.CustomObject(func(o client.Object) { o.SetNamespace(ns) })
	}
	watch := func(list string) options.Framework {
		return options.OptOverride(func(o *config.Options) { o.WatchNamespaces = list })
	}
	type servingFramework interface {
		CreateHTTPServer(ctx context.Context, t *testing.T, serverName string, o ...options.Server) int32
		CreateService(ctx context.Context, t *testing.T, serverPort int32, o ...options.Object) *corev1.Service
		CreateIngress(ctx context.Context, t *testing.T, svc *corev1.Service, o ...options.Object) (*networkingv1.Ingress, string)
	}
	serve := func(t *testing.T, f servingFramework, ns string, o ...options.Object) (*networkingv1.Ingress, string) {
		port := f.CreateHTTPServer(ctx, t, "rbac-"+ns)
		svc := f.CreateService(ctx, t, port, inNamespace(ns))
		return f.CreateIngress(ctx, t, svc, append([]options.Object{inNamespace(ns)}, o...)...)
	}

	t.Run("default cluster role", func(t *testing.T) {
		user := "serve-cluster"
		f := framework.NewFramework(ctx, t, options.ControllerUser(user))
		f.GrantClusterRole(ctx, t, user, rules)
		f.CreateNamespace(ctx, t, "team-a")
		f.CreateNamespace(ctx, t, "team-c")
		f.StartController(ctx, t)

		_, hostA := serve(t, f, "team-a")
		_, hostC := serve(t, f, "team-c")
		f.Request(ctx, t, http.MethodGet, hostA, "/", options.ExpectResponseCode(http.StatusOK))
		f.Request(ctx, t, http.MethodGet, hostC, "/", options.ExpectResponseCode(http.StatusOK))
	})

	t.Run("list serves only listed", func(t *testing.T) {
		user := "serve-cluster-list"
		f := framework.NewFramework(ctx, t, options.ControllerUser(user), watch("team-a,team-b"))
		f.GrantClusterRole(ctx, t, user, rules)
		f.CreateNamespace(ctx, t, "team-a")
		f.CreateNamespace(ctx, t, "team-b")
		f.CreateNamespace(ctx, t, "team-c")
		f.StartController(ctx, t)

		_, hostA := serve(t, f, "team-a")
		_, hostC := serve(t, f, "team-c")
		f.Request(ctx, t, http.MethodGet, hostA, "/", options.ExpectResponseCode(http.StatusOK))
		f.Request(ctx, t, http.MethodGet, hostC, "/", options.ExpectResponseCode(http.StatusNotFound))
	})

	t.Run("denied namespace does not block others", func(t *testing.T) {
		user := "serve-roles"
		f := framework.NewFramework(ctx, t, options.ControllerUser(user), watch("team-a,team-b,team-c"))
		f.GrantClusterRole(ctx, t, user, framework.ClusterScopedRules())
		for _, ns := range []string{"team-a", "team-b", "default"} {
			f.GrantNamespace(ctx, t, user, ns, rules)
		}
		f.CreateNamespace(ctx, t, "team-c")
		f.StartController(ctx, t)

		ingA, hostA := serve(t, f, "team-a")
		_, hostC := serve(t, f, "team-c")
		f.Request(ctx, t, http.MethodGet, hostA, "/", options.ExpectResponseCode(http.StatusOK))
		f.Request(ctx, t, http.MethodGet, hostC, "/", options.ExpectResponseCode(http.StatusNotFound))

		// changes made after startup are applied
		cli := f.Client()
		require.NoError(t, retry.RetryOnConflict(retry.DefaultRetry, func() error {
			ing := networkingv1.Ingress{}
			if err := cli.Get(ctx, client.ObjectKeyFromObject(ingA), &ing); err != nil {
				return err
			}
			ing.Spec.Rules[0].HTTP.Paths[0].Path = "/app"
			return cli.Update(ctx, &ing)
		}))
		f.Request(ctx, t, http.MethodGet, hostA, "/", options.ExpectResponseCode(http.StatusNotFound))
		f.Request(ctx, t, http.MethodGet, hostA, "/app", options.ExpectResponseCode(http.StatusOK))
	})

	t.Run("cross-namespace in list mode", func(t *testing.T) {
		user := "serve-cross"
		f := framework.NewFramework(ctx, t, options.ControllerUser(user), options.OptOverride(func(o *config.Options) {
			o.WatchNamespaces = "team-a,team-b"
			o.AllowCrossNamespace = true
		}))
		f.GrantClusterRole(ctx, t, user, rules)
		users := map[string][]byte{"auth": []byte("usr1::clear1\n")}
		for _, ns := range []string{"team-a", "team-b", "team-c"} {
			f.CreateNamespace(ctx, t, ns)
			f.CreateSecret(ctx, t, users, options.CustomObject(func(o client.Object) {
				o.SetNamespace(ns)
				o.SetName("users")
			}))
		}
		f.StartController(ctx, t)

		// a userlist from a listed namespace is used
		_, hostB := serve(t, f, "team-a", options.AddConfigKeyAnnotation(ingtypes.BackAuthSecret, "team-b/users"))
		f.Request(ctx, t, http.MethodGet, hostB, "/", options.ExpectResponseCode(http.StatusUnauthorized))

		// a userlist from a namespace that is not listed denies the path. The /public
		// Ingress avoids a single-path deny, which renders an empty "if" condition.
		port := f.CreateHTTPServer(ctx, t, "rbac-cross")
		svc := f.CreateService(ctx, t, port, inNamespace("team-a"))
		_, hostC := f.CreateIngress(ctx, t, svc, inNamespace("team-a"),
			options.AddConfigKeyAnnotation(ingtypes.BackAuthSecret, "team-c/users"))
		f.CreateIngress(ctx, t, svc, options.CustomHostName(hostC), options.CustomObject(func(o client.Object) {
			o.SetNamespace("team-a")
			o.(*networkingv1.Ingress).Spec.Rules[0].HTTP.Paths[0].Path = "/public"
		}))
		f.Request(ctx, t, http.MethodGet, hostC, "/public", options.ExpectResponseCode(http.StatusOK))
		f.Request(ctx, t, http.MethodGet, hostC, "/", options.ExpectResponseCode(http.StatusForbidden))
	})

	t.Run("controller namespace is private in list mode", func(t *testing.T) {
		// Secrets of the controller namespace are cached for the controller's
		// own use, but an Ingress can't read them unless the namespace is listed
		user := "serve-private"
		f := framework.NewFramework(ctx, t, options.ControllerUser(user), options.OptOverride(func(o *config.Options) {
			o.WatchNamespaces = "team-a,team-b"
			o.AllowCrossNamespace = true
		}))
		f.GrantClusterRole(ctx, t, user, framework.ClusterScopedRules())
		for _, ns := range []string{"team-a", "team-b", "default"} {
			f.GrantNamespace(ctx, t, user, ns, rules)
		}
		users := map[string][]byte{"auth": []byte("usr1::clear1\n")}
		for _, ns := range []string{"team-b", "default"} {
			f.CreateSecret(ctx, t, users, options.CustomObject(func(o client.Object) {
				o.SetNamespace(ns)
				o.SetName("users")
			}))
		}
		f.StartController(ctx, t)

		// a userlist from another listed namespace is used
		_, hostB := serve(t, f, "team-a", options.AddConfigKeyAnnotation(ingtypes.BackAuthSecret, "team-b/users"))
		f.Request(ctx, t, http.MethodGet, hostB, "/", options.ExpectResponseCode(http.StatusUnauthorized))

		// a userlist from the controller namespace denies the path, with a /public
		// Ingress for the same reason as in the cross-namespace test
		port := f.CreateHTTPServer(ctx, t, "rbac-private")
		svc := f.CreateService(ctx, t, port, inNamespace("team-a"))
		_, host := f.CreateIngress(ctx, t, svc, inNamespace("team-a"),
			options.AddConfigKeyAnnotation(ingtypes.BackAuthSecret, "default/users"))
		f.CreateIngress(ctx, t, svc, options.CustomHostName(host), options.CustomObject(func(o client.Object) {
			o.SetNamespace("team-a")
			o.(*networkingv1.Ingress).Spec.Rules[0].HTTP.Paths[0].Path = "/public"
		}))
		f.Request(ctx, t, http.MethodGet, host, "/public", options.ExpectResponseCode(http.StatusOK))
		f.Request(ctx, t, http.MethodGet, host, "/", options.ExpectResponseCode(http.StatusForbidden))
	})
}
