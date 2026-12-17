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
	"strings"
	"time"

	"github.com/go-logr/logr"
	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	authorizationv1client "k8s.io/client-go/kubernetes/typed/authorization/v1"
	"k8s.io/client-go/rest"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

var (
	configMapsKind      = schema.GroupResource{Resource: "configmaps"}
	podsKind            = schema.GroupResource{Resource: "pods"}
	servicesKind        = schema.GroupResource{Resource: "services"}
	secretsKind         = schema.GroupResource{Resource: "secrets"}
	endpointSlicesKind  = schema.GroupResource{Group: "discovery.k8s.io", Resource: "endpointslices"}
	namespacesKind      = schema.GroupResource{Resource: "namespaces"}
	nodesKind           = schema.GroupResource{Resource: "nodes"}
	ingressesKind       = schema.GroupResource{Group: "networking.k8s.io", Resource: "ingresses"}
	ingressClassesKind  = schema.GroupResource{Group: "networking.k8s.io", Resource: "ingressclasses"}
	gatewayClassesKind  = schema.GroupResource{Group: gatewayv1.GroupName, Resource: "gatewayclasses"}
	gatewaysKind        = schema.GroupResource{Group: gatewayv1.GroupName, Resource: "gateways"}
	httpRoutesKind      = schema.GroupResource{Group: gatewayv1.GroupName, Resource: "httproutes"}
	tlsRoutesKind       = schema.GroupResource{Group: gatewayv1.GroupName, Resource: "tlsroutes"}
	tcpRoutesKind       = schema.GroupResource{Group: gatewayv1.GroupName, Resource: "tcproutes"}
	referenceGrantsKind = schema.GroupResource{Group: gatewayv1.GroupName, Resource: "referencegrants"}
)

// controllerNamespaceKinds are cached in the controller namespace whatever
// --watch-namespaces says.
var controllerNamespaceKinds = []schema.GroupResource{configMapsKind, podsKind, servicesKind, secretsKind, endpointSlicesKind}

type cachedAPIs struct {
	ingress        bool
	ingressClass   bool
	gateway        bool
	tlsRoute       bool
	tcpRoute       bool
	referenceGrant bool
	nodes          bool
}

type rbacRequirements struct {
	watchNamespaces     []string
	controllerNamespace string
	// kinds are cached in each watched namespace, or cluster-wide
	kinds        []schema.GroupResource
	clusterKinds []schema.GroupResource
	// cached along the controller namespace with --watch-namespaces
	configMapNamespaces []string
}

func newRBACRequirements(watchNamespaces []string, controllerNamespace string, apis cachedAPIs) rbacRequirements {
	req := rbacRequirements{
		watchNamespaces:     watchNamespaces,
		controllerNamespace: controllerNamespace,
	}
	if apis.ingress {
		req.kinds = append(req.kinds, ingressesKind)
	}
	req.kinds = append(req.kinds, servicesKind, endpointSlicesKind, secretsKind, podsKind)
	if apis.gateway {
		req.kinds = append(req.kinds, gatewaysKind, httpRoutesKind)
	}
	if apis.tlsRoute {
		req.kinds = append(req.kinds, tlsRoutesKind)
	}
	if apis.tcpRoute {
		req.kinds = append(req.kinds, tcpRoutesKind)
	}
	if apis.referenceGrant {
		req.kinds = append(req.kinds, referenceGrantsKind)
	}

	if apis.ingressClass {
		req.clusterKinds = append(req.clusterKinds, ingressClassesKind)
	}
	if apis.gateway {
		// the allowedRoutes selectors of Gateway listeners read Namespaces
		req.clusterKinds = append(req.clusterKinds, gatewayClassesKind, namespacesKind)
	}
	if apis.nodes {
		req.clusterKinds = append(req.clusterKinds, nodesKind)
	}
	return req
}

type rbacCheck struct {
	namespace string // empty means cluster-wide
	kinds     []schema.GroupResource
	err       func(denied string) error
}

// requiredChecks stop the controller when they fail, in this order.
func (req rbacRequirements) requiredChecks() []rbacCheck {
	checks := []rbacCheck{{
		kinds: req.clusterKinds,
		err: func(denied string) error {
			return fmt.Errorf("cannot list/watch %s. These are cluster-scoped: grant them with a ClusterRole and restart", denied)
		},
	}}
	if len(req.watchNamespaces) == 0 {
		// covers the controller namespace too, so a missing ClusterRole rule
		// isn't reported as a missing Role in the controller namespace
		return append(checks, rbacCheck{
			// ConfigMaps are cached cluster-wide too
			kinds: append(slices.Clone(req.kinds), configMapsKind),
			err: func(denied string) error {
				return fmt.Errorf("configured to watch all namespaces, but cannot list/watch %s cluster-wide. "+
					"Grant them with a ClusterRole and restart, "+
					"or set --watch-namespaces to the namespaces the controller has access to", denied)
			},
		})
	}
	if ns := req.controllerNamespace; ns != "" {
		checks = append(checks, rbacCheck{
			namespace: ns,
			kinds:     controllerNamespaceKinds,
			err: func(denied string) error {
				return fmt.Errorf("cannot list/watch %s in the controller namespace %s. "+
					"The controller needs these to run. Grant them with a Role in %s and restart", denied, ns, ns)
			},
		})
	}
	for _, ns := range req.configMapNamespaces {
		if ns == req.controllerNamespace {
			continue
		}
		checks = append(checks, rbacCheck{
			namespace: ns,
			kinds:     []schema.GroupResource{configMapsKind},
			err: func(string) error {
				return fmt.Errorf("cannot list/watch configmaps in namespace %s, where a ConfigMap named on the command line is. "+
					"Grant them with a Role in %s and restart", ns, ns)
			},
		})
	}
	return checks
}

// checkRBAC tells whether the cache can sync. It returns the watched
// namespaces the controller has access to, nil for all namespaces, and
// warnings to log.
func checkRBAC(ctx context.Context, reviews authorizationv1client.SelfSubjectAccessReviewInterface, req rbacRequirements) ([]string, []string, error) {
	for _, check := range req.requiredChecks() {
		denied, err := deniedKinds(ctx, reviews, check.namespace, check.kinds)
		if err != nil {
			return nil, nil, err
		}
		if len(denied) > 0 {
			return nil, nil, check.err(kindNames(denied))
		}
	}
	if len(req.watchNamespaces) == 0 {
		return nil, nil, nil
	}
	return checkWatchNamespaces(ctx, reviews, req)
}

// checkWatchNamespaces leaves out the watched namespaces the controller has
// no access to, so that the others are still served.
func checkWatchNamespaces(ctx context.Context, reviews authorizationv1client.SelfSubjectAccessReviewInterface, req rbacRequirements) ([]string, []string, error) {
	clusterDenied, err := deniedKinds(ctx, reviews, "", req.kinds)
	if err != nil {
		return nil, nil, err
	}
	var warnings []string
	var clusterAllowed []schema.GroupResource
	for _, kind := range req.kinds {
		if !slices.Contains(clusterDenied, kind) {
			clusterAllowed = append(clusterAllowed, kind)
		}
	}
	if len(clusterAllowed) > 0 {
		warnings = append(warnings, fmt.Sprintf("--watch-namespaces is set, but the controller can list/watch %s in every namespace. "+
			"That's more access than it needs. Redeploy it with per-namespace Roles only, not a ClusterRole.", kindNames(clusterAllowed)))
	}
	var namespaces []string
	for _, ns := range req.watchNamespaces {
		// a kind allowed cluster-wide is allowed in every namespace
		denied, err := deniedKinds(ctx, reviews, ns, clusterDenied)
		if err != nil {
			return nil, nil, err
		}
		if len(denied) > 0 {
			warnings = append(warnings, fmt.Sprintf("cannot list/watch %s in namespace %s, which is listed in --watch-namespaces. "+
				"Ingresses and Gateway routes in %s will not be served. "+
				"Grant access with a Role or RoleBinding in %s and restart the controller.",
				kindNames(denied), ns, ns, ns))
			continue
		}
		namespaces = append(namespaces, ns)
	}
	if len(namespaces) == 0 {
		return nil, warnings, fmt.Errorf("none of the namespaces in --watch-namespaces can be watched")
	}
	return namespaces, warnings, nil
}

var rbacRetryInterval = time.Second

const rbacRetryMaxInterval = 8 * time.Second

// checkRBACRetry retries checkRBAC with backoff while something is denied,
// for up to timeout: permissions created along with the controller, such as
// a RoleBinding applied with its Deployment, may not exist yet.
func checkRBACRetry(ctx context.Context, log logr.Logger, timeout time.Duration, reviews authorizationv1client.SelfSubjectAccessReviewInterface, req rbacRequirements) ([]string, []string, error) {
	deadline := time.Now().Add(timeout)
	interval := rbacRetryInterval
	for retry := false; ; retry = true {
		namespaces, warnings, err := checkRBAC(ctx, reviews, req)
		denied := err != nil || len(namespaces) < len(req.watchNamespaces)
		remaining := time.Until(deadline)
		if !denied || remaining <= 0 {
			return namespaces, warnings, err
		}
		if !retry {
			reason := "some namespaces in --watch-namespaces can't be watched"
			if err != nil {
				reason = err.Error()
			}
			log.Info(fmt.Sprintf("the startup RBAC check did not pass, retrying for up to %s (--rbac-check-timeout)", timeout), "reason", reason)
		}
		wait := min(interval, remaining)
		log.V(1).Info("retrying the RBAC check", "after", wait.String(), "err", fmt.Sprint(err), "warnings", warnings)
		select {
		case <-ctx.Done():
			return namespaces, warnings, err
		case <-time.After(wait):
		}
		interval = min(interval*2, rbacRetryMaxInterval)
	}
}

// checkPermissions runs the startup RBAC check, logs its warnings, and
// returns the watched namespaces the controller has access to, nil for all
// namespaces. With --watch-namespaces it also checks that refs point to the
// controller namespace or to a watched namespace.
func checkPermissions(ctx context.Context, log logr.Logger, kubeConfig *rest.Config, timeout time.Duration, req rbacRequirements, refs []commandLineRef) ([]string, error) {
	reviews, err := newSelfSubjectAccessReviews(kubeConfig)
	if err != nil {
		return nil, err
	}
	namespaces, warnings, err := checkRBACRetry(ctx, log, timeout, reviews, req)
	for _, warning := range warnings {
		log.Info("WARNING: " + warning)
	}
	if err != nil {
		return nil, err
	}
	if len(namespaces) > 0 {
		// read from the cache, which holds only the watched and the controller namespaces
		if err := checkCommandLineRefs(refs, req.watchNamespaces, namespaces, req.controllerNamespace); err != nil {
			return nil, err
		}
	}
	return namespaces, nil
}

// newSelfSubjectAccessReviews skips client-side rate limiting: there is one
// review per kind, verb and namespace, and the default 5 QPS would add
// seconds of startup per watched namespace.
func newSelfSubjectAccessReviews(config *rest.Config) (authorizationv1client.SelfSubjectAccessReviewInterface, error) {
	config = rest.CopyConfig(config)
	config.QPS = -1
	client, err := authorizationv1client.NewForConfig(config)
	if err != nil {
		return nil, err
	}
	return client.SelfSubjectAccessReviews(), nil
}

func deniedKinds(ctx context.Context, reviews authorizationv1client.SelfSubjectAccessReviewInterface, namespace string, kinds []schema.GroupResource) ([]schema.GroupResource, error) {
	var denied []schema.GroupResource
	for _, kind := range kinds {
		for _, verb := range []string{"list", "watch"} {
			review, err := reviews.Create(ctx, &authorizationv1.SelfSubjectAccessReview{
				Spec: authorizationv1.SelfSubjectAccessReviewSpec{
					ResourceAttributes: &authorizationv1.ResourceAttributes{
						Namespace: namespace,
						Verb:      verb,
						Group:     kind.Group,
						Resource:  kind.Resource,
					},
				},
			}, metav1.CreateOptions{})
			if err != nil {
				return nil, fmt.Errorf("cannot check RBAC with SelfSubjectAccessReview: %w", err)
			}
			if !review.Status.Allowed {
				denied = append(denied, kind)
				break
			}
		}
	}
	return denied, nil
}

func kindNames(kinds []schema.GroupResource) string {
	names := make([]string, len(kinds))
	for i, kind := range kinds {
		names[i] = kind.Resource
	}
	return strings.Join(names, ", ")
}

// referenceNamespaces returns namespace and the namespaces of the
// "namespace/name" references, without duplicates.
func referenceNamespaces(namespace string, refs ...string) []string {
	var namespaces []string
	if namespace != "" {
		namespaces = append(namespaces, namespace)
	}
	for _, ref := range refs {
		ns, _, found := strings.Cut(ref, "/")
		if found && ns != "" && !slices.Contains(namespaces, ns) {
			namespaces = append(namespaces, ns)
		}
	}
	return namespaces
}

// secretContent returns the Secret of a "secret://namespace/name" or
// "namespace/name" option, or an empty string for a file.
func secretContent(ref string) string {
	if proto, content, found := strings.Cut(ref, "://"); found {
		if proto != "secret" {
			return ""
		}
		return content
	}
	return ref
}

type commandLineRef struct {
	flag string
	kind string
	name string
}

// commandLineRefs are the Secrets and Services named on the command line.
func commandLineRefs(opt *Options, acmeSecretKeyName string) []commandLineRef {
	refs := []commandLineRef{
		{flag: "default-ssl-certificate", kind: "Secret", name: secretContent(opt.DefSSLCertificate)},
		{flag: "default-backend-service", kind: "Service", name: opt.DefaultSvc},
	}
	if opt.UpdateStatus {
		refs = append(refs, commandLineRef{flag: "publish-service", kind: "Service", name: opt.PublishService})
	}
	if opt.AcmeServer {
		refs = append(refs, commandLineRef{flag: "acme-secret-key-name", kind: "Secret", name: acmeSecretKeyName})
	}
	return refs
}

// checkCommandLineRefs fails if a reference is outside the controller
// namespace and the watched namespaces left after the RBAC check.
func checkCommandLineRefs(refs []commandLineRef, requested, watchNamespaces []string, controllerNamespace string) error {
	for _, ref := range refs {
		ns, _, found := strings.Cut(ref.name, "/")
		if !found || ns == controllerNamespace || slices.Contains(watchNamespaces, ns) {
			continue
		}
		if slices.Contains(requested, ns) {
			return fmt.Errorf("cannot read %s '%s' of --%s: namespace %s is listed in --watch-namespaces, "+
				"but the controller has no access to it, see the warning above", ref.kind, ref.name, ref.flag, ns)
		}
		return fmt.Errorf("cannot read %s '%s' of --%s: namespace %s is not listed in --watch-namespaces. "+
			"Add %s to --watch-namespaces, which also serves its Ingress and Gateway resources, "+
			"or move the %s to the controller namespace %s or to a listed namespace",
			ref.kind, ref.name, ref.flag, ns, ns, ref.kind, controllerNamespace)
	}
	return nil
}
