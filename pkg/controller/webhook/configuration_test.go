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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/version"
	fakediscovery "k8s.io/client-go/discovery/fake"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/utils/ptr"
)

func TestRulesLeaveOutBackendAddresses(t *testing.T) {
	rules := Rules()
	require.NotEmpty(t, rules)
	for _, rule := range rules {
		assert.Equal(t, []admissionregistrationv1.OperationType{
			admissionregistrationv1.Create, admissionregistrationv1.Update, admissionregistrationv1.Delete,
		}, rule.Operations)
		for _, resource := range rule.Resources {
			assert.NotContains(t, []string{"endpointslices", "endpoints", "pods"}, resource)
			// a wildcard would bring them back, and a subresource would bring the status updates
			assert.NotContains(t, resource, "*")
			assert.NotContains(t, resource, "/")
		}
	}
}

func TestMatchConditions(t *testing.T) {
	testCases := map[string]struct {
		serviceAccount string
		expNames       []string
		expLast        string
	}{
		"no controller service account": {
			expNames: []string{"config-change", "not-helm-or-token-secret"},
		},
		"controller service account": {
			serviceAccount: "ingress:n42-gateway",
			expNames:       []string{"config-change", "not-helm-or-token-secret", "not-the-controller"},
			expLast:        "request.userInfo.username != 'system:serviceaccount:ingress:n42-gateway'",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			conditions := MatchConditions(test.serviceAccount)
			var names []string
			for _, condition := range conditions {
				names = append(names, condition.Name)
			}
			assert.Equal(t, test.expNames, names)
			if test.expLast != "" {
				assert.Equal(t, test.expLast, conditions[len(conditions)-1].Expression)
			}
		})
	}
}

func TestNewValidatingWebhookConfiguration(t *testing.T) {
	clientConfig := admissionregistrationv1.WebhookClientConfig{URL: ptr.To("https://127.0.0.1:8443" + WebhookPath)}
	vwc := NewValidatingWebhookConfiguration("n42-gateway", clientConfig, admissionregistrationv1.Fail, 5, "ingress:n42-gateway")
	assert.Equal(t, "n42-gateway", vwc.Name)
	require.Len(t, vwc.Webhooks, 1)
	wh := vwc.Webhooks[0]
	assert.Equal(t, "validate.n42-gateway.github.io", wh.Name)
	assert.Equal(t, clientConfig, wh.ClientConfig)
	assert.Equal(t, Rules(), wh.Rules)
	assert.Equal(t, MatchConditions("ingress:n42-gateway"), wh.MatchConditions)
	assert.Equal(t, ptr.To(admissionregistrationv1.Fail), wh.FailurePolicy)
	assert.Equal(t, ptr.To(int32(5)), wh.TimeoutSeconds)
	assert.Equal(t, ptr.To(admissionregistrationv1.SideEffectClassNone), wh.SideEffects)
	assert.Equal(t, []string{"v1"}, wh.AdmissionReviewVersions)
}

func TestCheckServerVersion(t *testing.T) {
	testCases := map[string]struct {
		gitVersion string
		err        error
		expOld     bool
		expErr     string
	}{
		"oldest supported by the controller": {
			gitVersion: "v1.23.5",
			expOld:     true,
			expErr:     "the webhook needs Kubernetes 1.30 or newer: the API server runs v1.23.5, which drops the match conditions of the webhook configuration",
		},
		"one before the first supported": {
			gitVersion: "v1.29.15",
			expOld:     true,
			expErr:     "the webhook needs Kubernetes 1.30 or newer: the API server runs v1.29.15, which drops the match conditions of the webhook configuration",
		},
		"first supported": {
			gitVersion: "v1.30.0",
		},
		"managed cluster suffix": {
			gitVersion: "v1.30.5-gke.1014001",
		},
		"latest": {
			gitVersion: "v1.35.0",
		},
		"unknown version": {
			gitVersion: "unknown",
			expErr:     `parsing the version of the API server: could not parse "unknown" as version`,
		},
		"discovery error": {
			err:    errors.New("connection refused"),
			expErr: "reading the version of the API server: connection refused",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			dc := &fakediscovery.FakeDiscovery{
				Fake:               &k8stesting.Fake{},
				FakedServerVersion: &version.Info{GitVersion: test.gitVersion},
			}
			if test.err != nil {
				dc.AddReactor("get", "version", func(k8stesting.Action) (bool, runtime.Object, error) {
					return true, nil, test.err
				})
			}
			err := CheckServerVersion(dc)
			if test.expErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.EqualError(t, err, test.expErr)
			assert.Equal(t, test.expOld, errors.Is(err, ErrServerTooOld))
		})
	}
}
