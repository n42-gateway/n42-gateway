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

package framework

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// IngressReadRules are what the controller needs to serve Ingress
// resources. Bound with a Role, IngressClasses have no effect.
func IngressReadRules() []rbacv1.PolicyRule {
	read := []string{"get", "list", "watch"}
	return []rbacv1.PolicyRule{
		{APIGroups: []string{""}, Resources: []string{"configmaps", "pods", "services", "secrets"}, Verbs: read},
		{APIGroups: []string{"discovery.k8s.io"}, Resources: []string{"endpointslices"}, Verbs: read},
		{APIGroups: []string{"networking.k8s.io"}, Resources: []string{"ingresses", "ingressclasses"}, Verbs: read},
		{APIGroups: []string{"coordination.k8s.io"}, Resources: []string{"leases"}, Verbs: []string{"get", "create", "update"}},
		{APIGroups: []string{"", "events.k8s.io"}, Resources: []string{"events"}, Verbs: []string{"create", "patch"}},
	}
}

// GatewayReadRules are what the controller needs to serve Gateway API
// resources in a namespace.
func GatewayReadRules() []rbacv1.PolicyRule {
	return []rbacv1.PolicyRule{
		{
			APIGroups: []string{"gateway.networking.k8s.io"},
			Resources: []string{"gateways", "httproutes", "tlsroutes", "tcproutes", "referencegrants"},
			Verbs:     []string{"get", "list", "watch"},
		},
		{
			APIGroups: []string{"gateway.networking.k8s.io"},
			Resources: []string{"gateways/status", "httproutes/status", "tlsroutes/status", "tcproutes/status"},
			Verbs:     []string{"update"},
		},
	}
}

// ClusterScopedRules are what the controller needs cluster-wide, whatever
// --watch-namespaces says.
func ClusterScopedRules() []rbacv1.PolicyRule {
	read := []string{"get", "list", "watch"}
	return []rbacv1.PolicyRule{
		{APIGroups: []string{"networking.k8s.io"}, Resources: []string{"ingressclasses"}, Verbs: read},
		{APIGroups: []string{"gateway.networking.k8s.io"}, Resources: []string{"gatewayclasses"}, Verbs: read},
		{APIGroups: []string{"gateway.networking.k8s.io"}, Resources: []string{"gatewayclasses/status"}, Verbs: []string{"update"}},
		{APIGroups: []string{""}, Resources: []string{"namespaces"}, Verbs: read},
	}
}

// CreateNamespace creates a namespace, doing nothing if it already exists.
func (f *framework) CreateNamespace(ctx context.Context, t *testing.T, name string) {
	f.CreateNamespaceLabels(ctx, t, name, nil)
}

func (f *framework) CreateNamespaceLabels(ctx context.Context, t *testing.T, name string, labels map[string]string) {
	ns := corev1.Namespace{}
	ns.Name = name
	ns.Labels = labels
	err := f.cli.Create(ctx, &ns)
	if !apierrors.IsAlreadyExists(err) {
		require.NoError(t, err)
	}
}

// GrantClusterRole grants rules to user until the test ends.
func (f *framework) GrantClusterRole(ctx context.Context, t *testing.T, user string, rules []rbacv1.PolicyRule) {
	role := rbacv1.ClusterRole{}
	role.Name = rbacName(user)
	role.Rules = rules
	f.createRBAC(ctx, t, &role)

	binding := rbacv1.ClusterRoleBinding{}
	binding.Name = role.Name
	binding.RoleRef = rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: role.Name}
	binding.Subjects = []rbacv1.Subject{{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: user}}
	f.createRBAC(ctx, t, &binding)
}

// GrantNamespace grants rules to user in namespace until the test ends.
func (f *framework) GrantNamespace(ctx context.Context, t *testing.T, user, namespace string, rules []rbacv1.PolicyRule) {
	f.CreateNamespace(ctx, t, namespace)

	role := rbacv1.Role{}
	role.Namespace = namespace
	role.Name = rbacName(user)
	role.Rules = rules
	f.createRBAC(ctx, t, &role)

	binding := rbacv1.RoleBinding{}
	binding.Namespace = namespace
	binding.Name = role.Name
	binding.RoleRef = rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: role.Name}
	binding.Subjects = []rbacv1.Subject{{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: user}}
	f.createRBAC(ctx, t, &binding)
}

var rbacNameSeq atomic.Int32

func rbacName(user string) string {
	return fmt.Sprintf("%s-%d", user, rbacNameSeq.Add(1))
}

func (f *framework) createRBAC(ctx context.Context, t *testing.T, obj client.Object) {
	err := f.cli.Create(ctx, obj)
	require.NoError(t, err)
	t.Cleanup(func() {
		err := f.cli.Delete(context.Background(), obj)
		if !apierrors.IsNotFound(err) {
			require.NoError(t, err)
		}
	})
}
