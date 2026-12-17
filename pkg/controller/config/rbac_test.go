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

package config

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	authorizationv1 "k8s.io/api/authorization/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	authorizationv1client "k8s.io/client-go/kubernetes/typed/authorization/v1"
	clienttesting "k8s.io/client-go/testing"
)

// fakeReviews answers SelfSubjectAccessReviews with allow, which receives
// "<namespace>/<resource>.<group>", with an empty namespace for cluster-wide.
func fakeReviews(allow func(key, verb string) (bool, error)) authorizationv1client.SelfSubjectAccessReviewInterface {
	client := fake.NewClientset()
	client.PrependReactor("create", "selfsubjectaccessreviews", func(action clienttesting.Action) (bool, runtime.Object, error) {
		review := action.(clienttesting.CreateAction).GetObject().(*authorizationv1.SelfSubjectAccessReview)
		attr := review.Spec.ResourceAttributes
		key := attr.Namespace + "/" + schema.GroupResource{Group: attr.Group, Resource: attr.Resource}.String()
		allowed, err := allow(key, attr.Verb)
		if err != nil {
			return true, nil, err
		}
		review.Status.Allowed = allowed
		return true, review, nil
	})
	return client.AuthorizationV1().SelfSubjectAccessReviews()
}

func grant(namespace string, kinds ...schema.GroupResource) []string {
	keys := make([]string, len(kinds))
	for i, kind := range kinds {
		keys[i] = namespace + "/" + kind.String()
	}
	return keys
}

func TestNewRBACRequirements(t *testing.T) {
	core := []schema.GroupResource{servicesKind, endpointSlicesKind, secretsKind, podsKind}
	testCases := map[string]struct {
		apis                 cachedAPIs
		expectedKinds        []schema.GroupResource
		expectedClusterKinds []schema.GroupResource
	}{
		"no optional API": {
			expectedKinds: core,
		},
		"ingress": {
			apis:                 cachedAPIs{ingress: true, ingressClass: true},
			expectedKinds:        slices.Concat([]schema.GroupResource{ingressesKind}, core),
			expectedClusterKinds: []schema.GroupResource{ingressClassesKind},
		},
		"ingress without the IngressClass API": {
			apis:          cachedAPIs{ingress: true},
			expectedKinds: slices.Concat([]schema.GroupResource{ingressesKind}, core),
		},
		"gateway API": {
			apis:                 cachedAPIs{gateway: true},
			expectedKinds:        slices.Concat(core, []schema.GroupResource{gatewaysKind, httpRoutesKind}),
			expectedClusterKinds: []schema.GroupResource{gatewayClassesKind, namespacesKind},
		},
		"gateway API with every route kind and ReferenceGrant": {
			apis:                 cachedAPIs{gateway: true, tlsRoute: true, tcpRoute: true, referenceGrant: true},
			expectedKinds:        slices.Concat(core, []schema.GroupResource{gatewaysKind, httpRoutesKind, tlsRoutesKind, tcpRoutesKind, referenceGrantsKind}),
			expectedClusterKinds: []schema.GroupResource{gatewayClassesKind, namespacesKind},
		},
		"ingress, gateway API and status from nodes": {
			apis:                 cachedAPIs{ingress: true, ingressClass: true, gateway: true, nodes: true},
			expectedKinds:        slices.Concat([]schema.GroupResource{ingressesKind}, core, []schema.GroupResource{gatewaysKind, httpRoutesKind}),
			expectedClusterKinds: []schema.GroupResource{ingressClassesKind, gatewayClassesKind, namespacesKind, nodesKind},
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			req := newRBACRequirements([]string{"team-a"}, "ingress", test.apis)
			assert.Equal(t, []string{"team-a"}, req.watchNamespaces)
			assert.Equal(t, "ingress", req.controllerNamespace)
			assert.Equal(t, test.expectedKinds, req.kinds)
			assert.Equal(t, test.expectedClusterKinds, req.clusterKinds)
		})
	}
}

func TestCheckRBACRetry(t *testing.T) {
	rbacRetryInterval = time.Millisecond
	t.Cleanup(func() { rbacRetryInterval = time.Second })

	// reviews allows team-a, and team-b from attempt grantedAt on
	reviews := func(grantedAt int) (authorizationv1client.SelfSubjectAccessReviewInterface, *int) {
		attempts := 0
		client := fakeReviews(func(key, verb string) (bool, error) {
			// the first review of each attempt, in both modes
			if key == "/ingressclasses.networking.k8s.io" && verb == "list" {
				attempts++
			}
			allowed := slices.Concat(grant("", ingressClassesKind), grant("ingress", controllerNamespaceKinds...), []string{"team-a/secrets"})
			if grantedAt > 0 && attempts >= grantedAt {
				allowed = append(allowed, "team-b/secrets")
			}
			return slices.Contains(allowed, key), nil
		})
		return client, &attempts
	}
	kinds := []schema.GroupResource{secretsKind}
	clusterKinds := []schema.GroupResource{ingressClassesKind}
	req := rbacRequirements{watchNamespaces: []string{"team-a", "team-b"}, kinds: kinds, clusterKinds: clusterKinds, controllerNamespace: "ingress"}

	t.Run("access granted while retrying", func(t *testing.T) {
		client, attempts := reviews(3)
		namespaces, warnings, err := checkRBACRetry(context.Background(), logr.Discard(), time.Minute, client, req)
		require.NoError(t, err)
		assert.Equal(t, []string{"team-a", "team-b"}, namespaces)
		assert.Empty(t, warnings)
		assert.Equal(t, 3, *attempts)
	})

	t.Run("still denied at the timeout", func(t *testing.T) {
		client, attempts := reviews(0)
		namespaces, warnings, err := checkRBACRetry(context.Background(), logr.Discard(), 20*time.Millisecond, client, req)
		require.NoError(t, err)
		assert.Equal(t, []string{"team-a"}, namespaces)
		assert.Len(t, warnings, 1)
		assert.Greater(t, *attempts, 1)
	})

	t.Run("no retry without timeout", func(t *testing.T) {
		client, attempts := reviews(2)
		namespaces, _, err := checkRBACRetry(context.Background(), logr.Discard(), 0, client, req)
		require.NoError(t, err)
		assert.Equal(t, []string{"team-a"}, namespaces)
		assert.Equal(t, 1, *attempts)
	})

	t.Run("no retry when nothing is denied", func(t *testing.T) {
		client, attempts := reviews(1)
		_, _, err := checkRBACRetry(context.Background(), logr.Discard(), time.Minute, client, req)
		require.NoError(t, err)
		assert.Equal(t, 1, *attempts)
	})

	t.Run("a fatal error is retried, then returned", func(t *testing.T) {
		client, attempts := reviews(0)
		_, _, err := checkRBACRetry(context.Background(), logr.Discard(), 20*time.Millisecond, client, rbacRequirements{kinds: kinds, clusterKinds: clusterKinds, controllerNamespace: "ingress"})
		require.ErrorContains(t, err, "configured to watch all namespaces")
		assert.Greater(t, *attempts, 1)
	})
}

func TestCheckRBAC(t *testing.T) {
	kinds := []schema.GroupResource{ingressesKind, secretsKind, gatewaysKind, httpRoutesKind}
	clusterKinds := []schema.GroupResource{ingressClassesKind, gatewayClassesKind, namespacesKind}
	clusterScoped := grant("", clusterKinds...)
	clusterRole := slices.Concat(grant("", kinds...), grant("", configMapsKind), clusterScoped)
	controllerRole := grant("ingress", controllerNamespaceKinds...)
	roles := func(namespaces ...string) []string {
		allowed := slices.Concat(clusterScoped, controllerRole)
		for _, ns := range namespaces {
			allowed = append(allowed, grant(ns, kinds...)...)
		}
		return allowed
	}
	testCases := map[string]struct {
		allowed             []string
		watchNamespaces     []string
		controllerNamespace string
		configMapNamespaces []string
		apiError            bool
		expected            []string
		expectedWarnings    []string
		expectedErr         string
	}{
		"all namespaces, cluster role": {
			allowed:             slices.Concat(clusterRole, controllerRole),
			controllerNamespace: "ingress",
		},
		"all namespaces, roles only": {
			allowed:             roles("team-a"),
			controllerNamespace: "ingress",
			expectedErr:         "configured to watch all namespaces, but cannot list/watch ingresses, secrets, gateways, httproutes, configmaps cluster-wide. Grant them with a ClusterRole and restart, or set --watch-namespaces to the namespaces the controller has access to",
		},
		"all namespaces, cluster role without configmaps": {
			allowed:             slices.Concat(grant("", kinds...), clusterScoped, controllerRole),
			controllerNamespace: "ingress",
			expectedErr:         "configured to watch all namespaces, but cannot list/watch configmaps cluster-wide. Grant them with a ClusterRole and restart, or set --watch-namespaces to the namespaces the controller has access to",
		},
		"all namespaces, cluster role missing a kind, without controller role": {
			// reported as cluster-wide, not as missing in the controller namespace
			allowed:             slices.Concat(grant("", ingressesKind, gatewaysKind, httpRoutesKind, configMapsKind), clusterScoped),
			controllerNamespace: "ingress",
			expectedErr:         "configured to watch all namespaces, but cannot list/watch secrets cluster-wide. Grant them with a ClusterRole and restart, or set --watch-namespaces to the namespaces the controller has access to",
		},
		"gateway cluster-scoped kinds denied": {
			allowed:             slices.Concat(grant("", kinds...), grant("", configMapsKind, ingressClassesKind), controllerRole),
			controllerNamespace: "ingress",
			expectedErr:         "cannot list/watch gatewayclasses, namespaces. These are cluster-scoped: grant them with a ClusterRole and restart",
		},
		"cluster-scoped kinds denied, list": {
			allowed:             slices.Concat(controllerRole, grant("team-a", kinds...)),
			watchNamespaces:     []string{"team-a"},
			controllerNamespace: "ingress",
			expectedErr:         "cannot list/watch ingressclasses, gatewayclasses, namespaces. These are cluster-scoped: grant them with a ClusterRole and restart",
		},
		"list, roles": {
			allowed:             roles("team-a", "team-b"),
			watchNamespaces:     []string{"team-a", "team-b"},
			controllerNamespace: "ingress",
			expected:            []string{"team-a", "team-b"},
		},
		"list, cluster role": {
			allowed:             slices.Concat(clusterRole, controllerRole),
			watchNamespaces:     []string{"team-a"},
			controllerNamespace: "ingress",
			expected:            []string{"team-a"},
			expectedWarnings: []string{
				"--watch-namespaces is set, but the controller can list/watch ingresses, secrets, gateways, httproutes in every namespace. That's more access than it needs. Redeploy it with per-namespace Roles only, not a ClusterRole.",
			},
		},
		"list, a namespace without role": {
			allowed:             roles("team-a"),
			watchNamespaces:     []string{"team-a", "team-c"},
			controllerNamespace: "ingress",
			expected:            []string{"team-a"},
			expectedWarnings: []string{
				"cannot list/watch ingresses, secrets, gateways, httproutes in namespace team-c, which is listed in --watch-namespaces. Ingresses and Gateway routes in team-c will not be served. Grant access with a Role or RoleBinding in team-c and restart the controller.",
			},
		},
		"list, a namespace missing gateway kinds": {
			allowed:             append(roles("team-a"), grant("team-c", ingressesKind, secretsKind)...),
			watchNamespaces:     []string{"team-a", "team-c"},
			controllerNamespace: "ingress",
			expected:            []string{"team-a"},
			expectedWarnings: []string{
				"cannot list/watch gateways, httproutes in namespace team-c, which is listed in --watch-namespaces. Ingresses and Gateway routes in team-c will not be served. Grant access with a Role or RoleBinding in team-c and restart the controller.",
			},
		},
		"list, gateways granted in another API group": {
			allowed:             append(roles("team-a"), grant("team-c", ingressesKind, secretsKind, httpRoutesKind, schema.GroupResource{Resource: "gateways"})...),
			watchNamespaces:     []string{"team-a", "team-c"},
			controllerNamespace: "ingress",
			expected:            []string{"team-a"},
			expectedWarnings: []string{
				"cannot list/watch gateways in namespace team-c, which is listed in --watch-namespaces. Ingresses and Gateway routes in team-c will not be served. Grant access with a Role or RoleBinding in team-c and restart the controller.",
			},
		},
		"list, no namespace with role": {
			allowed:             roles(),
			watchNamespaces:     []string{"team-c"},
			controllerNamespace: "ingress",
			expectedWarnings: []string{
				"cannot list/watch ingresses, secrets, gateways, httproutes in namespace team-c, which is listed in --watch-namespaces. Ingresses and Gateway routes in team-c will not be served. Grant access with a Role or RoleBinding in team-c and restart the controller.",
			},
			expectedErr: "none of the namespaces in --watch-namespaces can be watched",
		},
		"controller namespace without role": {
			allowed:             slices.Concat(clusterScoped, grant("team-a", kinds...), grant("ingress", podsKind)),
			watchNamespaces:     []string{"team-a"},
			controllerNamespace: "ingress",
			expectedErr:         "cannot list/watch configmaps, services, secrets, endpointslices in the controller namespace ingress. The controller needs these to run. Grant them with a Role in ingress and restart",
		},
		"list, configmap in another namespace": {
			allowed:             append(roles("team-a"), grant("platform", configMapsKind)...),
			watchNamespaces:     []string{"team-a"},
			controllerNamespace: "ingress",
			configMapNamespaces: []string{"ingress", "platform"},
			expected:            []string{"team-a"},
		},
		"list, configmap in another namespace denied": {
			allowed:             roles("team-a"),
			watchNamespaces:     []string{"team-a"},
			controllerNamespace: "ingress",
			configMapNamespaces: []string{"ingress", "platform"},
			expectedErr:         "cannot list/watch configmaps in namespace platform, where a ConfigMap named on the command line is. Grant them with a Role in platform and restart",
		},
		"all namespaces, configmap in another namespace": {
			allowed:             slices.Concat(clusterRole, controllerRole),
			controllerNamespace: "ingress",
			configMapNamespaces: []string{"ingress", "platform"},
		},
		"no controller namespace": {
			allowed:         roles("team-a"),
			watchNamespaces: []string{"team-a"},
			expected:        []string{"team-a"},
		},
		"api error": {
			apiError:    true,
			expectedErr: "cannot check RBAC with SelfSubjectAccessReview: connection refused",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			reviews := fakeReviews(func(key, _ string) (bool, error) {
				if test.apiError {
					return false, fmt.Errorf("connection refused")
				}
				return slices.Contains(test.allowed, key), nil
			})
			namespaces, warnings, err := checkRBAC(context.Background(), reviews, rbacRequirements{
				watchNamespaces:     test.watchNamespaces,
				controllerNamespace: test.controllerNamespace,
				kinds:               kinds,
				clusterKinds:        clusterKinds,
				configMapNamespaces: test.configMapNamespaces,
			})
			if test.expectedErr != "" {
				assert.EqualError(t, err, test.expectedErr)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, test.expected, namespaces)
			assert.Equal(t, test.expectedWarnings, warnings)
		})
	}
}

func TestReferenceNamespaces(t *testing.T) {
	assert.Equal(t, []string{"ingress", "platform", "tcp"},
		referenceNamespaces("ingress", "platform/global", "", "ingress/acme", "tcp/services", "platform/reload", "no-namespace"))
	assert.Equal(t, []string{"platform"}, referenceNamespaces("", "platform/global"))
	assert.Empty(t, referenceNamespaces(""))
}

func TestSecretContent(t *testing.T) {
	assert.Equal(t, "certs/wildcard", secretContent("certs/wildcard"))
	assert.Equal(t, "certs/wildcard", secretContent("secret://certs/wildcard"))
	assert.Equal(t, "", secretContent("file:///etc/certs/wildcard.pem"))
	assert.Equal(t, "", secretContent(""))
}

func TestCheckCommandLineRefs(t *testing.T) {
	testCases := map[string]struct {
		ref         commandLineRef
		expectedErr string
	}{
		"not set": {
			ref: commandLineRef{flag: "default-ssl-certificate", kind: "Secret"},
		},
		"no namespace": {
			ref: commandLineRef{flag: "default-ssl-certificate", kind: "Secret", name: "wildcard"},
		},
		"controller namespace": {
			ref: commandLineRef{flag: "default-ssl-certificate", kind: "Secret", name: "ingress/wildcard"},
		},
		"watched namespace": {
			ref: commandLineRef{flag: "default-ssl-certificate", kind: "Secret", name: "team-a/wildcard"},
		},
		"not watched": {
			ref:         commandLineRef{flag: "default-ssl-certificate", kind: "Secret", name: "certs/wildcard"},
			expectedErr: "cannot read Secret 'certs/wildcard' of --default-ssl-certificate: namespace certs is not listed in --watch-namespaces. Add certs to --watch-namespaces, which also serves its Ingress and Gateway resources, or move the Secret to the controller namespace ingress or to a listed namespace",
		},
		"listed without access": {
			ref:         commandLineRef{flag: "default-backend-service", kind: "Service", name: "team-c/backend"},
			expectedErr: "cannot read Service 'team-c/backend' of --default-backend-service: namespace team-c is listed in --watch-namespaces, but the controller has no access to it, see the warning above",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			err := checkCommandLineRefs([]commandLineRef{test.ref}, []string{"team-a", "team-c"}, []string{"team-a"}, "ingress")
			if test.expectedErr != "" {
				assert.EqualError(t, err, test.expectedErr)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
