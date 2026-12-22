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
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	api "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"
)

func testScheme() *runtime.Scheme {
	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(gatewayv1beta1.Install(scheme))
	utilruntime.Must(gatewayv1.Install(scheme))
	return scheme
}

var (
	gkService   = schema.GroupKind{Kind: "Service"}
	gkHTTPRoute = schema.GroupKind{Group: gatewayv1.GroupName, Kind: "HTTPRoute"}
)

func svcJSON(t *testing.T, name string, ann map[string]string, labels map[string]string) []byte {
	t.Helper()
	data, err := json.Marshal(&api.Service{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: name, Annotations: ann, Labels: labels}})
	require.NoError(t, err)
	return data
}

func newTestOverlay(t *testing.T, candidate *Candidate, objs ...client.Object) *overlayClient {
	t.Helper()
	scheme := testScheme()
	base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).Build()
	return newOverlayClient(base, scheme, candidate)
}

func storedSvc(name string) *api.Service {
	return &api.Service{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: name, Annotations: map[string]string{"v": "stored"}}}
}

func TestCandidateString(t *testing.T) {
	testCases := map[string]struct {
		candidate Candidate
		expected  string
	}{
		"namespaced": {
			candidate: Candidate{GroupKind: schema.GroupKind{Group: "networking.k8s.io", Kind: "Ingress"}, Namespace: "default", Name: "app"},
			expected:  "Ingress default/app",
		},
		"cluster scoped": {
			candidate: Candidate{GroupKind: schema.GroupKind{Group: "networking.k8s.io", Kind: "IngressClass"}, Name: "n42"},
			expected:  "IngressClass n42",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, test.expected, test.candidate.String())
		})
	}
}

func TestOverlayGetReturnsCandidate(t *testing.T) {
	o := newTestOverlay(t, &Candidate{GroupKind: gkService, Namespace: "default", Name: "app",
		Object: svcJSON(t, "app", map[string]string{"v": "new"}, nil)}, storedSvc("app"))
	svc := &api.Service{}
	require.NoError(t, o.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "app"}, svc))
	assert.Equal(t, "new", svc.Annotations["v"])
	assert.True(t, o.read)
}

func TestOverlayGetOtherObjectIsNotRead(t *testing.T) {
	o := newTestOverlay(t, &Candidate{GroupKind: gkService, Namespace: "default", Name: "app",
		Object: svcJSON(t, "app", nil, nil)}, storedSvc("other"))
	svc := &api.Service{}
	require.NoError(t, o.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "other"}, svc))
	assert.Equal(t, "stored", svc.Annotations["v"])
	assert.False(t, o.read)
}

func TestOverlayGetDeletedIsNotFound(t *testing.T) {
	o := newTestOverlay(t, &Candidate{GroupKind: gkService, Namespace: "default", Name: "app",
		OldObject: svcJSON(t, "app", nil, nil)}, storedSvc("app"))
	err := o.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "app"}, &api.Service{})
	assert.True(t, apierrors.IsNotFound(err))
	assert.True(t, o.read)
}

func TestOverlayGetDecodesOtherVersion(t *testing.T) {
	route := gatewayv1beta1.HTTPRoute{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "r", Annotations: map[string]string{"v": "new"}}}
	route.APIVersion = "gateway.networking.k8s.io/v1beta1"
	route.Kind = "HTTPRoute"
	data, err := json.Marshal(&route)
	require.NoError(t, err)
	o := newTestOverlay(t, &Candidate{GroupKind: gkHTTPRoute, Namespace: "default", Name: "r", Object: data})
	got := &gatewayv1.HTTPRoute{}
	require.NoError(t, o.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "r"}, got))
	assert.Equal(t, "new", got.Annotations["v"])
	assert.Equal(t, schema.GroupVersionKind{Group: gatewayv1.GroupName, Version: "v1", Kind: "HTTPRoute"}, got.GroupVersionKind())
	assert.True(t, o.read)
}

func TestOverlayGetDecodesTLSRouteV1Alpha2(t *testing.T) {
	data := []byte(`{"apiVersion":"gateway.networking.k8s.io/v1alpha2","kind":"TLSRoute","metadata":{"namespace":"default","name":"r"},"spec":{"hostnames":["app.local"]}}`)
	o := newTestOverlay(t, &Candidate{GroupKind: schema.GroupKind{Group: gatewayv1.GroupName, Kind: "TLSRoute"},
		Namespace: "default", Name: "r", Object: data})
	got := &gatewayv1.TLSRoute{}
	require.NoError(t, o.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "r"}, got))
	assert.Equal(t, []gatewayv1.Hostname{"app.local"}, got.Spec.Hostnames)
	assert.Equal(t, schema.GroupVersionKind{Group: gatewayv1.GroupName, Version: "v1", Kind: "TLSRoute"}, got.GroupVersionKind())
	assert.True(t, o.read)
}

func TestOverlayGetDecodeErrorNamesCandidate(t *testing.T) {
	o := newTestOverlay(t, &Candidate{GroupKind: gkService, Namespace: "default", Name: "app", Object: []byte(`{`)})
	err := o.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "app"}, &api.Service{})
	assert.ErrorContains(t, err, "decoding Service default/app: ")
}

func TestOverlayGetReplacesReusedObject(t *testing.T) {
	o := newTestOverlay(t, &Candidate{GroupKind: gkService, Namespace: "default", Name: "app",
		Object: svcJSON(t, "app", map[string]string{"v": "new"}, nil)})
	svc := &api.Service{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"stale": "x"}, Annotations: map[string]string{"stale": "x"}}}
	require.NoError(t, o.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "app"}, svc))
	assert.Equal(t, map[string]string{"v": "new"}, svc.Annotations)
	assert.Empty(t, svc.Labels)
}

func TestOverlayList(t *testing.T) {
	testCases := map[string]struct {
		candidate *Candidate
		opts      []client.ListOption
		expNames  []string
		expRead   bool
	}{
		"update replaces": {
			candidate: &Candidate{GroupKind: gkService, Namespace: "default", Name: "a", Object: svcJSON(t, "a", map[string]string{"v": "new"}, nil)},
			expNames:  []string{"a=new", "b=stored"},
			expRead:   true,
		},
		"create adds": {
			candidate: &Candidate{GroupKind: gkService, Namespace: "default", Name: "c", Object: svcJSON(t, "c", map[string]string{"v": "new"}, nil)},
			expNames:  []string{"a=stored", "b=stored", "c=new"},
			expRead:   true,
		},
		"delete removes": {
			candidate: &Candidate{GroupKind: gkService, Namespace: "default", Name: "a", OldObject: svcJSON(t, "a", nil, nil)},
			expNames:  []string{"b=stored"},
			expRead:   true,
		},
		"other namespace": {
			candidate: &Candidate{GroupKind: gkService, Namespace: "default", Name: "c", Object: svcJSON(t, "c", nil, nil)},
			opts:      []client.ListOption{client.InNamespace("other")},
			expNames:  []string{},
		},
		"label selector excludes": {
			candidate: &Candidate{GroupKind: gkService, Namespace: "default", Name: "c", Object: svcJSON(t, "c", nil, map[string]string{"app": "x"})},
			opts:      []client.ListOption{client.MatchingLabels{"app": "y"}},
			expNames:  []string{},
		},
		"other kind": {
			candidate: &Candidate{GroupKind: schema.GroupKind{Group: "networking.k8s.io", Kind: "Ingress"}, Namespace: "default", Name: "c", Object: []byte(`{}`)},
			expNames:  []string{"a=stored", "b=stored"},
		},
		"nil candidate": {
			expNames: []string{"a=stored", "b=stored"},
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			o := newTestOverlay(t, test.candidate, storedSvc("a"), storedSvc("b"))
			list := &api.ServiceList{}
			require.NoError(t, o.List(context.Background(), list, test.opts...))
			names := []string{}
			for _, svc := range list.Items {
				names = append(names, svc.Name+"="+svc.Annotations["v"])
			}
			assert.ElementsMatch(t, test.expNames, names)
			assert.Equal(t, test.expRead, o.read)
		})
	}
}

func TestOverlayListUpdateLeavesLabelSelector(t *testing.T) {
	stored := storedSvc("a")
	stored.Labels = map[string]string{"app": "x"}
	o := newTestOverlay(t, &Candidate{GroupKind: gkService, Namespace: "default", Name: "a",
		Object: svcJSON(t, "a", nil, map[string]string{"app": "y"})}, stored)
	list := &api.ServiceList{}
	require.NoError(t, o.List(context.Background(), list, client.MatchingLabels{"app": "x"}))
	assert.Empty(t, list.Items)
	assert.True(t, o.read)
}

func TestOverlayListSetsKindOfReadType(t *testing.T) {
	testCases := map[string][]byte{
		"other version": []byte(`{"apiVersion":"gateway.networking.k8s.io/v1","kind":"HTTPRoute","metadata":{"namespace":"default","name":"r"}}`),
		"without kind":  []byte(`{"metadata":{"namespace":"default","name":"r"}}`),
	}
	for name, object := range testCases {
		t.Run(name, func(t *testing.T) {
			o := newTestOverlay(t, &Candidate{GroupKind: gkHTTPRoute, Namespace: "default", Name: "r", Object: object})
			list := &gatewayv1beta1.HTTPRouteList{}
			require.NoError(t, o.List(context.Background(), list))
			require.Len(t, list.Items, 1)
			gvk := list.Items[0].GroupVersionKind()
			assert.Equal(t, "HTTPRoute", gvk.Kind)
			assert.Equal(t, gatewayv1.GroupName, gvk.Group)
			assert.Equal(t, "v1beta1", gvk.Version)
		})
	}
}

func TestOverlayListFailsOnUnsupportedOptions(t *testing.T) {
	gkIngress := schema.GroupKind{Group: "networking.k8s.io", Kind: "Ingress"}
	testCases := map[string]struct {
		groupKind schema.GroupKind
		opt       client.ListOption
		expErr    bool
	}{
		"field selector":      {groupKind: gkService, opt: client.MatchingFields{"metadata.name": "a"}, expErr: true},
		"limit":               {groupKind: gkService, opt: client.Limit(1), expErr: true},
		"limit on other kind": {groupKind: gkIngress, opt: client.Limit(1)},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			o := newTestOverlay(t, &Candidate{GroupKind: test.groupKind, Namespace: "default", Name: "a", Object: svcJSON(t, "a", nil, nil)}, storedSvc("a"))
			err := o.List(context.Background(), &api.ServiceList{}, test.opt)
			if !test.expErr {
				require.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, "cannot list Service with a field selector or a limit")
		})
	}
}

func TestOverlayClusterScoped(t *testing.T) {
	ctx := context.Background()
	class := func(name, v string) *networking.IngressClass {
		return &networking.IngressClass{ObjectMeta: metav1.ObjectMeta{Name: name, Annotations: map[string]string{"v": v}}}
	}
	data, err := json.Marshal(class("n42", "new"))
	require.NoError(t, err)
	candidate := &Candidate{GroupKind: schema.GroupKind{Group: "networking.k8s.io", Kind: "IngressClass"}, Name: "n42", Object: data}

	t.Run("get", func(t *testing.T) {
		o := newTestOverlay(t, candidate, class("n42", "stored"), class("other", "stored"))
		got := &networking.IngressClass{}
		require.NoError(t, o.Get(ctx, client.ObjectKey{Name: "n42"}, got))
		assert.Equal(t, "new", got.Annotations["v"])
		assert.True(t, o.read)
	})
	t.Run("list", func(t *testing.T) {
		o := newTestOverlay(t, candidate, class("n42", "stored"), class("other", "stored"))
		list := &networking.IngressClassList{}
		require.NoError(t, o.List(ctx, list))
		names := []string{}
		for _, item := range list.Items {
			names = append(names, item.Name+"="+item.Annotations["v"])
		}
		assert.ElementsMatch(t, []string{"n42=new", "other=stored"}, names)
		assert.True(t, o.read)
	})
}

func TestOverlayNilCandidateGetPassesThrough(t *testing.T) {
	o := newTestOverlay(t, nil, storedSvc("a"))
	svc := &api.Service{}
	require.NoError(t, o.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "a"}, svc))
	assert.Equal(t, "stored", svc.Annotations["v"])
	assert.False(t, o.read)
}

func TestOverlayFailsWrites(t *testing.T) {
	ctx := context.Background()
	o := newTestOverlay(t, nil, storedSvc("a"))
	svc := storedSvc("a")
	assert.ErrorIs(t, o.Create(ctx, storedSvc("new")), errReadOnly)
	assert.ErrorIs(t, o.Update(ctx, svc), errReadOnly)
	assert.ErrorIs(t, o.Patch(ctx, svc, client.MergeFrom(svc)), errReadOnly)
	assert.ErrorIs(t, o.Delete(ctx, svc), errReadOnly)
	assert.ErrorIs(t, o.DeleteAllOf(ctx, &api.Service{}), errReadOnly)
	assert.ErrorIs(t, o.Apply(ctx, nil), errReadOnly)
	assert.ErrorIs(t, o.Status().Update(ctx, svc), errReadOnly)
	assert.ErrorIs(t, o.Status().Patch(ctx, svc, client.MergeFrom(svc)), errReadOnly)
	assert.ErrorIs(t, o.Status().Create(ctx, svc, svc), errReadOnly)
	assert.ErrorIs(t, o.Status().Apply(ctx, nil), errReadOnly)
	assert.ErrorIs(t, o.SubResource("status").Update(ctx, svc), errReadOnly)
	assert.ErrorIs(t, o.SubResource("status").Patch(ctx, svc, client.MergeFrom(svc)), errReadOnly)
	assert.ErrorIs(t, o.SubResource("status").Create(ctx, svc, svc), errReadOnly)
	assert.ErrorIs(t, o.SubResource("status").Apply(ctx, nil), errReadOnly)
	assert.ErrorIs(t, o.SubResource("status").Get(ctx, svc, svc), errReadOnly)

	stored := &api.Service{}
	require.NoError(t, o.Client.Get(ctx, client.ObjectKeyFromObject(svc), stored))
	assert.Equal(t, "stored", stored.Annotations["v"])
	assert.True(t, apierrors.IsNotFound(o.Client.Get(ctx, client.ObjectKey{Namespace: "default", Name: "new"}, &api.Service{})))
}

// a write method added by a new controller-runtime would reach the base through the embedded client
func TestOverlayOverridesEveryWriteMethod(t *testing.T) {
	assert.Equal(t, 6, reflect.TypeFor[client.Writer]().NumMethod())
	assert.Equal(t, 4, reflect.TypeFor[client.SubResourceWriter]().NumMethod())
}
