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

package webhook

import (
	"errors"
	"fmt"
	"strings"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/version"
	"k8s.io/client-go/discovery"
	"k8s.io/utils/ptr"
)

const (
	WebhookName = "validate.n42-gateway.github.io"
	WebhookPath = "/validate"
)

var ErrServerTooOld = errors.New("the webhook needs Kubernetes 1.30 or newer")

// availability: an older API server stores the webhook configuration without its match conditions, so with Fail the webhook blocks the creation of its own certificate
func CheckServerVersion(dc discovery.ServerVersionInterface) error {
	info, err := dc.ServerVersion()
	if err != nil {
		return fmt.Errorf("reading the version of the API server: %w", err)
	}
	serverVersion, err := version.ParseGeneric(info.GitVersion)
	if err != nil {
		return fmt.Errorf("parsing the version of the API server: %w", err)
	}
	if !serverVersion.AtLeast(version.MajorMinor(1, 30)) {
		return fmt.Errorf("%w: the API server runs %s, which drops the match conditions of the webhook configuration", ErrServerTooOld, info.GitVersion)
	}
	return nil
}

// the Helm chart has its own copy of the rules and of the match conditions, so a change here must go there too
func Rules() []admissionregistrationv1.RuleWithOperations {
	ops := []admissionregistrationv1.OperationType{admissionregistrationv1.Create, admissionregistrationv1.Update, admissionregistrationv1.Delete}
	rule := func(group string, resources ...string) admissionregistrationv1.RuleWithOperations {
		return admissionregistrationv1.RuleWithOperations{
			Operations: ops,
			Rule: admissionregistrationv1.Rule{
				APIGroups:   []string{group},
				APIVersions: []string{"*"},
				Resources:   resources,
				Scope:       ptr.To(admissionregistrationv1.AllScopes),
			},
		}
	}
	// EndpointSlice, Endpoints and Pod are left out, so backend IP changes during scaling never reach the webhook
	return []admissionregistrationv1.RuleWithOperations{
		rule("networking.k8s.io", "ingresses", "ingressclasses"),
		rule("", "services", "secrets", "configmaps"),
		rule("gateway.networking.k8s.io", "gateways", "gatewayclasses", "httproutes", "tlsroutes", "tcproutes", "referencegrants"),
	}
}

func MatchConditions(controllerServiceAccount, ownSecretPrefix string) []admissionregistrationv1.MatchCondition {
	// the API server drops requests that cannot change the configuration, so they cost no check
	conditions := []admissionregistrationv1.MatchCondition{
		{
			Name: "config-change",
			Expression: "request.operation != 'UPDATE' || " +
				"object.metadata.?annotations.orValue({}) != oldObject.metadata.?annotations.orValue({}) || " +
				"object.metadata.?labels.orValue({}) != oldObject.metadata.?labels.orValue({}) || " +
				"object.?spec.orValue({}) != oldObject.?spec.orValue({}) || " +
				"object.?data.orValue({}) != oldObject.?data.orValue({}) || " +
				"object.?stringData.orValue({}) != oldObject.?stringData.orValue({}) || " +
				"object.?binaryData.orValue({}) != oldObject.?binaryData.orValue({})",
		},
		{
			Name: "not-helm-or-token-secret",
			Expression: "request.kind.kind != 'Secret' || " +
				"!((request.operation == 'DELETE' ? oldObject : object).?type.orValue('') in " +
				"['helm.sh/release.v1', 'kubernetes.io/service-account-token'])",
		},
	}
	if controllerServiceAccount != "" {
		// security: the controller writes ACME secrets itself; checking them would only slow it down
		conditions = append(conditions, admissionregistrationv1.MatchCondition{
			Name:       "not-the-controller",
			Expression: "request.userInfo.username != 'system:serviceaccount:" + controllerServiceAccount + "'",
		})
	}
	// an empty prefix would also skip a delete of a collection, which has no name
	if namespace, prefix, _ := strings.Cut(ownSecretPrefix, "/"); prefix != "" {
		// availability: the webhook cannot serve without its certificate secrets, so a check would block their creation and renewal
		conditions = append(conditions, admissionregistrationv1.MatchCondition{
			Name: "not-own-certificate",
			// a delete of a collection has no request.name, and a plain read of it would fail the request
			Expression: "request.kind.kind != 'Secret' || request.namespace != '" + namespace + "' || !request.?name.orValue('').startsWith('" + prefix + "')",
		})
	}
	return conditions
}

// the integration tests create this one; an installed webhook gets its configuration from the Helm chart
func NewValidatingWebhookConfiguration(name string, clientConfig admissionregistrationv1.WebhookClientConfig, failurePolicy admissionregistrationv1.FailurePolicyType, timeoutSeconds int32, controllerServiceAccount, ownSecretPrefix string) *admissionregistrationv1.ValidatingWebhookConfiguration {
	return &admissionregistrationv1.ValidatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Webhooks: []admissionregistrationv1.ValidatingWebhook{{
			Name:                    WebhookName,
			ClientConfig:            clientConfig,
			Rules:                   Rules(),
			MatchConditions:         MatchConditions(controllerServiceAccount, ownSecretPrefix),
			FailurePolicy:           ptr.To(failurePolicy),
			MatchPolicy:             ptr.To(admissionregistrationv1.Equivalent),
			SideEffects:             ptr.To(admissionregistrationv1.SideEffectClassNone),
			TimeoutSeconds:          ptr.To(timeoutSeconds),
			AdmissionReviewVersions: []string{"v1"},
		}},
	}
}
