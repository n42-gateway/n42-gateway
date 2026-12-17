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

package launch

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	api "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
)

func TestCacheOptions(t *testing.T) {
	controllerPod := types.NamespacedName{Namespace: "ingress", Name: "controller"}
	namespaces := func(nsConfig map[string]cache.Config) []string {
		return slices.Sorted(maps.Keys(nsConfig))
	}
	cached := func(opts cache.Options, obj client.Object) []string {
		for o, byObject := range opts.ByObject {
			if reflect.TypeOf(o) == reflect.TypeOf(obj) {
				return namespaces(byObject.Namespaces)
			}
		}
		return namespaces(opts.DefaultNamespaces)
	}

	t.Run("all namespaces", func(t *testing.T) {
		opts := cacheOptions(&config.Config{ControllerPod: controllerPod})
		assert.Nil(t, opts.DefaultNamespaces)
		assert.Nil(t, opts.ByObject)
		assert.NotNil(t, opts.DefaultTransform)
	})

	t.Run("watched namespaces", func(t *testing.T) {
		opts := cacheOptions(&config.Config{
			WatchNamespaces:     []string{"team-a", "team-b"},
			ControllerPod:       controllerPod,
			ConfigMapNamespaces: []string{"ingress"},
		})
		withController := []string{"ingress", "team-a", "team-b"}
		assert.Equal(t, []string{"team-a", "team-b"}, namespaces(opts.DefaultNamespaces))
		assert.Equal(t, withController, cached(opts, &api.Pod{}))
		assert.Equal(t, withController, cached(opts, &api.Service{}))
		assert.Equal(t, withController, cached(opts, &api.Secret{}))
		assert.Equal(t, withController, cached(opts, &discoveryv1.EndpointSlice{}))
		assert.Equal(t, []string{"ingress"}, cached(opts, &api.ConfigMap{}))
	})

	t.Run("controller namespace watched", func(t *testing.T) {
		opts := cacheOptions(&config.Config{WatchNamespaces: []string{"team-a", "ingress"}, ControllerPod: controllerPod})
		assert.Equal(t, []string{"ingress", "team-a"}, cached(opts, &api.Secret{}))
	})

	t.Run("configmaps from other namespaces", func(t *testing.T) {
		opts := cacheOptions(&config.Config{
			WatchNamespaces:     []string{"team-a"},
			ControllerPod:       controllerPod,
			ConfigMapNamespaces: []string{"ingress", "platform", "tcp"},
		})
		assert.Equal(t, []string{"ingress", "platform", "tcp"}, cached(opts, &api.ConfigMap{}))
	})

	t.Run("controller namespace named default", func(t *testing.T) {
		opts := cacheOptions(&config.Config{
			WatchNamespaces:     []string{"team-a"},
			ControllerPod:       types.NamespacedName{Namespace: "default", Name: "controller"},
			ConfigMapNamespaces: []string{"default"},
		})
		assert.Equal(t, []string{"default", "team-a"}, cached(opts, &api.Secret{}))
		assert.Equal(t, []string{"default"}, cached(opts, &api.ConfigMap{}))
	})
}
