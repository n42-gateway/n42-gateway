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
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/types"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
)

func TestBuildResourceName(t *testing.T) {
	controllerPod := types.NamespacedName{Namespace: "ingress", Name: "controller"}
	cacheFor := func(watchNamespaces ...string) *c {
		cfg := &config.Config{WatchNamespaces: watchNamespaces, ControllerPod: controllerPod}
		return createCacheFacade(context.Background(), nil, cfg, nil, nil, nil, &svcLeader{})
	}
	allNamespaces := cacheFor()
	listed := cacheFor("team-a", "team-b")
	listedController := cacheFor("team-a", "ingress")

	testCases := map[string]struct {
		cache            *c
		defaultNamespace string
		resource         string
		cross            bool
		expected         string
		expectedErr      string
	}{
		"same namespace": {
			cache: listed, defaultNamespace: "team-a", resource: "crt", expected: "team-a/crt",
		},
		"cross namespace disabled": {
			cache: listed, defaultNamespace: "team-a", resource: "team-b/crt",
			expectedErr: "trying to read secret 'team-b/crt' cross namespaces 'team-b' and 'team-a', but cross-namespace reading is disabled",
		},
		"cross namespace": {
			cache: listed, defaultNamespace: "team-a", resource: "team-b/crt", cross: true, expected: "team-b/crt",
		},
		"into the controller namespace, all namespaces": {
			cache: allNamespaces, defaultNamespace: "team-a", resource: "ingress/crt", cross: true, expected: "ingress/crt",
		},
		"into the controller namespace, not listed": {
			cache: listed, defaultNamespace: "team-a", resource: "ingress/crt", cross: true,
			expectedErr: "trying to read secret 'ingress/crt' from the controller namespace, which is not listed in --watch-namespaces",
		},
		"into the controller namespace, listed": {
			cache: listedController, defaultNamespace: "team-a", resource: "ingress/crt", cross: true, expected: "ingress/crt",
		},
		"command line reference into the controller namespace": {
			cache: listed, resource: "ingress/crt", expected: "ingress/crt",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			ns, n, err := test.cache.buildResourceName(test.defaultNamespace, "secret", test.resource, test.cross)
			if test.expectedErr != "" {
				assert.EqualError(t, err, test.expectedErr)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, test.expected, ns+"/"+n)
		})
	}
}
