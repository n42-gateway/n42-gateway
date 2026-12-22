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
	"errors"
	"fmt"
	"reflect"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
)

type Candidate struct {
	GroupKind schema.GroupKind
	Namespace string
	Name      string
	Object    []byte // JSON of the new object, empty on DELETE
	OldObject []byte // JSON of the stored object, empty on CREATE
}

func (c *Candidate) String() string {
	if c.Namespace == "" {
		return c.GroupKind.Kind + " " + c.Name
	}
	return c.GroupKind.Kind + " " + c.Namespace + "/" + c.Name
}

func (c *Candidate) deleted() bool {
	return len(c.Object) == 0
}

// security: anyone who reaches the webhook port can send an admission request, so it must never cause a write
var errReadOnly = errors.New("the webhook client is read-only")

type overlayClient struct {
	client.Client
	scheme    *runtime.Scheme
	candidate *Candidate
	// a build that never read the candidate cannot depend on it
	read bool
}

func newOverlayClient(base client.Client, scheme *runtime.Scheme, candidate *Candidate) *overlayClient {
	return &overlayClient{Client: base, scheme: scheme, candidate: candidate}
}

func (o *overlayClient) isCandidateKind(obj runtime.Object) (schema.GroupVersionKind, bool, error) {
	if o.candidate == nil {
		return schema.GroupVersionKind{}, false, nil
	}
	gvk, err := apiutil.GVKForObject(obj, o.scheme)
	if err != nil {
		return schema.GroupVersionKind{}, false, err
	}
	return gvk, gvk.GroupKind() == o.candidate.GroupKind, nil
}

func (o *overlayClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	gvk, isKind, err := o.isCandidateKind(obj)
	if err != nil {
		return err
	}
	if !isKind || key.Namespace != o.candidate.Namespace || key.Name != o.candidate.Name {
		return o.Client.Get(ctx, key, obj, opts...)
	}
	o.read = true
	if o.candidate.deleted() {
		return apierrors.NewNotFound(schema.GroupResource{Group: o.candidate.GroupKind.Group, Resource: strings.ToLower(o.candidate.GroupKind.Kind)}, key.Name)
	}
	return o.decodeCandidate(obj, gvk)
}

func (o *overlayClient) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if o.candidate == nil {
		return o.Client.List(ctx, list, opts...)
	}
	listGVK, err := apiutil.GVKForObject(list, o.scheme)
	if err != nil {
		return err
	}
	itemGVK := listGVK.GroupVersion().WithKind(strings.TrimSuffix(listGVK.Kind, "List"))
	if itemGVK.GroupKind() != o.candidate.GroupKind {
		return o.Client.List(ctx, list, opts...)
	}
	listOpts := &client.ListOptions{}
	listOpts.ApplyOptions(opts)
	// fail closed: the overlay cannot apply these to the candidate, so the list could be wrong
	if listOpts.FieldSelector != nil || listOpts.Limit != 0 {
		return fmt.Errorf("the webhook client cannot list %s with a field selector or a limit", itemGVK.Kind)
	}
	if err := o.Client.List(ctx, list, opts...); err != nil {
		return err
	}
	if listOpts.Namespace != "" && listOpts.Namespace != o.candidate.Namespace {
		return nil
	}
	items, err := meta.ExtractList(list)
	if err != nil {
		return err
	}
	result := make([]runtime.Object, 0, len(items)+1)
	for _, item := range items {
		m, err := meta.Accessor(item)
		if err != nil {
			return err
		}
		if m.GetNamespace() == o.candidate.Namespace && m.GetName() == o.candidate.Name {
			o.read = true
			continue
		}
		result = append(result, item)
	}
	if !o.candidate.deleted() {
		item, err := o.scheme.New(itemGVK)
		if err != nil {
			return err
		}
		if err := o.decodeCandidate(item, itemGVK); err != nil {
			return err
		}
		m, err := meta.Accessor(item)
		if err != nil {
			return err
		}
		if listOpts.LabelSelector == nil || listOpts.LabelSelector.Matches(labels.Set(m.GetLabels())) {
			o.read = true
			result = append(result, item)
		}
	}
	return meta.SetList(list, result)
}

// plain JSON instead of the scheme decoder: the request may carry another version of the kind than the one read
func (o *overlayClient) decodeCandidate(obj runtime.Object, gvk schema.GroupVersionKind) error {
	// Unmarshal keeps the fields that the JSON does not set, and a caller may reuse obj
	reflect.ValueOf(obj).Elem().SetZero()
	if err := json.Unmarshal(o.candidate.Object, obj); err != nil {
		return fmt.Errorf("decoding %s: %w", o.candidate, err)
	}
	// the informer sets the kind of the read type, and the gateway converter attaches routes by it
	obj.GetObjectKind().SetGroupVersionKind(gvk)
	return nil
}

func (o *overlayClient) Create(context.Context, client.Object, ...client.CreateOption) error {
	return errReadOnly
}

func (o *overlayClient) Update(context.Context, client.Object, ...client.UpdateOption) error {
	return errReadOnly
}

func (o *overlayClient) Patch(context.Context, client.Object, client.Patch, ...client.PatchOption) error {
	return errReadOnly
}

func (o *overlayClient) Apply(context.Context, runtime.ApplyConfiguration, ...client.ApplyOption) error {
	return errReadOnly
}

func (o *overlayClient) Delete(context.Context, client.Object, ...client.DeleteOption) error {
	return errReadOnly
}

func (o *overlayClient) DeleteAllOf(context.Context, client.Object, ...client.DeleteAllOfOption) error {
	return errReadOnly
}

func (o *overlayClient) Status() client.SubResourceWriter {
	return readOnlySubResource{}
}

func (o *overlayClient) SubResource(string) client.SubResourceClient {
	return readOnlySubResource{}
}

type readOnlySubResource struct{}

// the base would read from the API server and skip the candidate; the build reads no subresource
func (readOnlySubResource) Get(context.Context, client.Object, client.Object, ...client.SubResourceGetOption) error {
	return errReadOnly
}

func (readOnlySubResource) Create(context.Context, client.Object, client.Object, ...client.SubResourceCreateOption) error {
	return errReadOnly
}

func (readOnlySubResource) Update(context.Context, client.Object, ...client.SubResourceUpdateOption) error {
	return errReadOnly
}

func (readOnlySubResource) Patch(context.Context, client.Object, client.Patch, ...client.SubResourcePatchOption) error {
	return errReadOnly
}

func (readOnlySubResource) Apply(context.Context, runtime.ApplyConfiguration, ...client.SubResourceApplyOption) error {
	return errReadOnly
}
