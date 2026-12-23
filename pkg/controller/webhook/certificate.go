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
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/go-logr/logr"
	"github.com/open-policy-agent/cert-controller/pkg/rotator"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/types"
	toolscache "k8s.io/client-go/tools/cache"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// the rotator only reads and updates the Secret of the certificate, so the webhook creates it
type CertSecret struct {
	Client        client.Client
	Key           types.NamespacedName
	Configuration string
	CertDir       string
	Interval      time.Duration
	Log           logr.Logger

	// the informer and the timer can have a new certificate at the same time
	writing sync.Mutex
}

func (s *CertSecret) Ensure(ctx context.Context) error {
	found := &corev1.Secret{}
	err := s.Client.Get(ctx, s.Key, found)
	if err == nil {
		if err := s.writeFiles(found); err != nil {
			return err
		}
		return s.adopt(ctx, found)
	}
	if !apierrors.IsNotFound(err) {
		return fmt.Errorf("reading Secret %s: %w", s.Key, err)
	}
	owner, err := s.owner(ctx)
	if err != nil {
		return err
	}
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: s.Key.Namespace,
			Name:      s.Key.Name,
			// no chart owns the Secret, so the garbage collector deletes it with the webhook configuration
			OwnerReferences: []metav1.OwnerReference{owner},
		},
		// the API server rejects a kubernetes.io/tls Secret that has no certificate yet
		Type: corev1.SecretTypeOpaque,
	}
	err = s.Client.Create(ctx, secret)
	// another replica created it first
	if apierrors.IsAlreadyExists(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("creating Secret %s: %w", s.Key, err)
	}
	s.Log.Info("created the Secret of the webhook certificate", "secret", s.Key.String())
	return nil
}

func (s *CertSecret) owner(ctx context.Context) (metav1.OwnerReference, error) {
	configuration := &admissionregistrationv1.ValidatingWebhookConfiguration{}
	if err := s.Client.Get(ctx, types.NamespacedName{Name: s.Configuration}, configuration); err != nil {
		return metav1.OwnerReference{}, fmt.Errorf("reading ValidatingWebhookConfiguration %s: %w", s.Configuration, err)
	}
	return metav1.OwnerReference{
		APIVersion: admissionregistrationv1.SchemeGroupVersion.String(),
		Kind:       "ValidatingWebhookConfiguration",
		Name:       configuration.Name,
		UID:        configuration.UID,
	}, nil
}

// a Secret that the webhook did not create, for example one of cert-manager, would stay after an uninstall with the CA key
func (s *CertSecret) adopt(ctx context.Context, secret *corev1.Secret) error {
	owner, err := s.owner(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(secret.OwnerReferences, func(ref metav1.OwnerReference) bool { return ref.UID == owner.UID }) {
		return nil
	}
	// a webhook configuration with this name and another UID was deleted, because the name is unique in the cluster
	secret.OwnerReferences = slices.DeleteFunc(secret.OwnerReferences, func(ref metav1.OwnerReference) bool {
		return ref.APIVersion == owner.APIVersion && ref.Kind == owner.Kind && ref.Name == owner.Name
	})
	secret.OwnerReferences = append(secret.OwnerReferences, owner)
	err = s.Client.Update(ctx, secret)
	// the rotator or another replica changed the Secret first, and the timer of Start tries again
	if apierrors.IsConflict(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("updating Secret %s: %w", s.Key, err)
	}
	s.Log.Info("made the webhook configuration the owner of the Secret of the webhook certificate", "secret", s.Key.String())
	return nil
}

// a Secret volume gets a new certificate only at the next sync of the kubelet, and it also holds the CA key
func (s *CertSecret) writeFiles(secret *corev1.Secret) error {
	files := []struct {
		name string
		data []byte
	}{
		// the server reads both files as soon as the rotator finds the certificate, so the key is first
		{corev1.TLSPrivateKeyKey, secret.Data[corev1.TLSPrivateKeyKey]},
		{corev1.TLSCertKey, secret.Data[corev1.TLSCertKey]},
	}
	s.writing.Lock()
	defer s.writing.Unlock()
	changed := false
	for _, file := range files {
		if len(file.data) == 0 {
			return nil
		}
		current, err := os.ReadFile(filepath.Join(s.CertDir, file.name))
		changed = changed || err != nil || !bytes.Equal(current, file.data)
	}
	// the server reads the certificate again after every change of a file
	if !changed {
		return nil
	}
	for _, file := range files {
		tmp := filepath.Join(s.CertDir, "."+file.name)
		if err := os.WriteFile(tmp, file.data, 0600); err != nil {
			return fmt.Errorf("writing the webhook certificate to %s: %w", s.CertDir, err)
		}
		// a rename, because the server must never read a part of a file
		if err := os.Rename(tmp, filepath.Join(s.CertDir, file.name)); err != nil {
			return fmt.Errorf("writing the webhook certificate to %s: %w", s.CertDir, err)
		}
	}
	s.Log.Info("wrote the webhook certificate", "dir", s.CertDir)
	return nil
}

// the timer of Start would leave the pod without its first certificate for up to a minute
func (s *CertSecret) SetupWithManager(ctx context.Context, mgr ctrl.Manager) error {
	informers, err := cache.New(mgr.GetConfig(), cache.Options{
		Scheme: mgr.GetScheme(),
		Mapper: mgr.GetRESTMapper(),
		ByObject: map[client.Object]cache.ByObject{&corev1.Secret{}: {
			Namespaces: map[string]cache.Config{s.Key.Namespace: {}},
			// the cache of the manager can leave out the namespace of the pod, and this one holds no other Secret
			Field: fields.OneTermEqualSelector("metadata.name", s.Key.Name),
		}},
	})
	if err != nil {
		return err
	}
	// the informer starts with the manager, so it cannot be in sync here
	informer, err := informers.GetInformer(ctx, &corev1.Secret{}, cache.BlockUntilSynced(false))
	if err != nil {
		return err
	}
	write := func(obj any) {
		if secret, isSecret := obj.(*corev1.Secret); isSecret {
			if err := s.writeFiles(secret); err != nil {
				s.Log.Error(err, "cannot write the webhook certificate")
			}
		}
	}
	_, err = informer.AddEventHandler(toolscache.ResourceEventHandlerFuncs{
		AddFunc:    write,
		UpdateFunc: func(_, obj any) { write(obj) },
	})
	if err != nil {
		return err
	}
	if err := mgr.Add(informers); err != nil {
		return err
	}
	return mgr.Add(s)
}

// the rotator never creates the Secret again after a delete
func (s *CertSecret) Start(ctx context.Context) error {
	ticker := time.NewTicker(s.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := s.Ensure(ctx); err != nil {
				s.Log.Error(err, "cannot keep the Secret and the files of the webhook certificate")
			}
		}
	}
}

func NewCertRotator(secret types.NamespacedName, configuration, service, certDir string, ready chan struct{}) *rotator.CertRotator {
	dnsName := service + "." + secret.Namespace + ".svc"
	return &rotator.CertRotator{
		SecretKey:      secret,
		CertDir:        certDir,
		CAName:         "n42-gateway-webhook-ca",
		CAOrganization: "n42-gateway",
		DNSName:        dnsName,
		ExtraDNSNames:  []string{dnsName + ".cluster.local"},
		IsReady:        ready,
		Webhooks:       []rotator.WebhookInfo{{Name: configuration, Type: rotator.Validating}},
	}
}
