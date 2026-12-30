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
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

var certSecretKey = types.NamespacedName{Namespace: "n42", Name: "webhook-tls"}

func certConfiguration() *admissionregistrationv1.ValidatingWebhookConfiguration {
	return &admissionregistrationv1.ValidatingWebhookConfiguration{
		ObjectMeta: metav1.ObjectMeta{Name: "webhook", UID: "uid-of-webhook"},
	}
}

func storedCertSecret() *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: certSecretKey.Namespace, Name: certSecretKey.Name},
		Data:       map[string][]byte{"tls.crt": []byte("stored")},
	}
}

func certOwner(uid types.UID) metav1.OwnerReference {
	return metav1.OwnerReference{
		APIVersion: "admissionregistration.k8s.io/v1",
		Kind:       "ValidatingWebhookConfiguration",
		Name:       "webhook",
		UID:        uid,
	}
}

func ownedCertSecret(owners ...metav1.OwnerReference) *corev1.Secret {
	secret := storedCertSecret()
	secret.OwnerReferences = owners
	return secret
}

func filledCertSecret(crt, key string) *corev1.Secret {
	secret := storedCertSecret()
	secret.Data = map[string][]byte{"ca.crt": []byte("ca"), "ca.key": []byte("ca key"), "tls.crt": []byte(crt), "tls.key": []byte(key)}
	return secret
}

func newCertSecret(cli client.Client) *CertSecret {
	return &CertSecret{Client: cli, Key: certSecretKey, Configuration: "webhook", Interval: 10 * time.Millisecond, Log: logr.Discard()}
}

func newCertSecretWithDir(t *testing.T, secret *corev1.Secret) *CertSecret {
	s := newCertSecret(fake.NewClientBuilder().WithObjects(certConfiguration(), secret).Build())
	s.CertDir = t.TempDir()
	return s
}

func writeCertFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0600))
	}
}

func TestCertSecretEnsure(t *testing.T) {
	notFound := func(ctx context.Context, cli client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		if _, isSecret := obj.(*corev1.Secret); isSecret {
			return apierrors.NewNotFound(schema.GroupResource{Resource: "secrets"}, key.Name)
		}
		return cli.Get(ctx, key, obj, opts...)
	}
	owner := certOwner("uid-of-webhook")
	certificate := metav1.OwnerReference{APIVersion: "cert-manager.io/v1", Kind: "Certificate", Name: "webhook", UID: "uid-of-certificate"}
	testCases := map[string]struct {
		objs       []client.Object
		get        func(ctx context.Context, cli client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error
		createErr  error
		updateErr  error
		expCreates int32
		expUpdates int32
		expErr     string
		expSecret  *corev1.Secret
	}{
		"absent": {
			objs:       []client.Object{certConfiguration()},
			expCreates: 1,
			expSecret: &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Namespace:       certSecretKey.Namespace,
					Name:            certSecretKey.Name,
					OwnerReferences: []metav1.OwnerReference{owner},
				},
				Type: corev1.SecretTypeOpaque,
			},
		},
		"present with the owner": {
			objs:      []client.Object{certConfiguration(), ownedCertSecret(owner)},
			expSecret: ownedCertSecret(owner),
		},
		"present with the owner and another one": {
			objs:      []client.Object{certConfiguration(), ownedCertSecret(certificate, owner)},
			expSecret: ownedCertSecret(certificate, owner),
		},
		"present without an owner": {
			objs:       []client.Object{certConfiguration(), storedCertSecret()},
			expUpdates: 1,
			expSecret:  ownedCertSecret(owner),
		},
		"present with another owner": {
			objs:       []client.Object{certConfiguration(), ownedCertSecret(certificate)},
			expUpdates: 1,
			expSecret:  ownedCertSecret(certificate, owner),
		},
		"present with the owner of an old webhook configuration": {
			objs:       []client.Object{certConfiguration(), ownedCertSecret(certOwner("uid-of-old-webhook"), certificate)},
			expUpdates: 1,
			expSecret:  ownedCertSecret(certificate, owner),
		},
		"present and changed by another writer after the read": {
			objs:       []client.Object{certConfiguration(), storedCertSecret()},
			updateErr:  apierrors.NewConflict(schema.GroupResource{Resource: "secrets"}, certSecretKey.Name, errors.New("changed")),
			expUpdates: 1,
			expSecret:  storedCertSecret(),
		},
		"present and the owner cannot be written": {
			objs:       []client.Object{certConfiguration(), storedCertSecret()},
			updateErr:  errors.New("no connection"),
			expUpdates: 1,
			expErr:     "updating Secret n42/webhook-tls: no connection",
			expSecret:  storedCertSecret(),
		},
		"present and no webhook configuration": {
			objs:      []client.Object{storedCertSecret()},
			expErr:    `reading ValidatingWebhookConfiguration webhook: validatingwebhookconfigurations.admissionregistration.k8s.io "webhook" not found`,
			expSecret: storedCertSecret(),
		},
		"created by another replica after the read": {
			objs:       []client.Object{certConfiguration(), storedCertSecret()},
			get:        notFound,
			expCreates: 1,
			expSecret:  storedCertSecret(),
		},
		"no webhook configuration": {
			expErr: `reading ValidatingWebhookConfiguration webhook: validatingwebhookconfigurations.admissionregistration.k8s.io "webhook" not found`,
		},
		"secret cannot be read": {
			objs: []client.Object{certConfiguration()},
			get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
				return errors.New("no connection")
			},
			expErr: "reading Secret n42/webhook-tls: no connection",
		},
		"secret cannot be created": {
			objs:       []client.Object{certConfiguration()},
			createErr:  errors.New("no connection"),
			expCreates: 1,
			expErr:     "creating Secret n42/webhook-tls: no connection",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			var creates, updates atomic.Int32
			cli := fake.NewClientBuilder().WithObjects(test.objs...).WithInterceptorFuncs(interceptor.Funcs{
				Get: test.get,
				Create: func(ctx context.Context, cli client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
					creates.Add(1)
					if test.createErr != nil {
						return test.createErr
					}
					return cli.Create(ctx, obj, opts...)
				},
				Update: func(ctx context.Context, cli client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
					updates.Add(1)
					if test.updateErr != nil {
						return test.updateErr
					}
					return cli.Update(ctx, obj, opts...)
				},
			}).Build()

			err := newCertSecret(cli).Ensure(context.Background())

			if test.expErr != "" {
				assert.EqualError(t, err, test.expErr)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, test.expCreates, creates.Load())
			assert.Equal(t, test.expUpdates, updates.Load())
			// a List, because a test case can replace the Get
			secrets := &corev1.SecretList{}
			require.NoError(t, cli.List(context.Background(), secrets))
			if test.expSecret == nil {
				assert.Empty(t, secrets.Items)
				return
			}
			require.Len(t, secrets.Items, 1)
			secrets.Items[0].ResourceVersion = ""
			assert.Equal(t, *test.expSecret, secrets.Items[0])
		})
	}
}

func TestCertSecretComesBackAfterDelete(t *testing.T) {
	cli := fake.NewClientBuilder().WithObjects(certConfiguration(), storedCertSecret()).Build()
	s := newCertSecret(cli)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Start(ctx) }()

	require.NoError(t, cli.Delete(ctx, storedCertSecret()))

	assert.Eventually(t, func() bool {
		secret := &corev1.Secret{}
		return cli.Get(ctx, certSecretKey, secret) == nil && len(secret.Data) == 0 && len(secret.OwnerReferences) == 1
	}, time.Second, 10*time.Millisecond)
	cancel()
	assert.NoError(t, <-done)
}

func TestCertSecretWritesFiles(t *testing.T) {
	oldFiles := map[string]string{"tls.crt": "old crt", "tls.key": "old key"}
	newFiles := map[string]string{"tls.crt": "crt", "tls.key": "key"}
	testCases := map[string]struct {
		secret   *corev1.Secret
		files    map[string]string
		expFiles map[string]string
	}{
		"first certificate": {
			secret:   filledCertSecret("crt", "key"),
			expFiles: newFiles,
		},
		"new certificate and key": {
			secret:   filledCertSecret("crt", "key"),
			files:    oldFiles,
			expFiles: newFiles,
		},
		"new certificate": {
			secret:   filledCertSecret("crt", "key"),
			files:    map[string]string{"tls.crt": "old crt", "tls.key": "key"},
			expFiles: newFiles,
		},
		"new key": {
			secret:   filledCertSecret("crt", "key"),
			files:    map[string]string{"tls.crt": "crt", "tls.key": "old key"},
			expFiles: newFiles,
		},
		"secret without data": {
			secret:   &corev1.Secret{ObjectMeta: storedCertSecret().ObjectMeta},
			files:    oldFiles,
			expFiles: oldFiles,
		},
		"secret without a key": {
			secret:   storedCertSecret(),
			files:    oldFiles,
			expFiles: oldFiles,
		},
		"secret without a certificate": {
			secret:   filledCertSecret("", "key"),
			expFiles: map[string]string{},
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			s := newCertSecretWithDir(t, test.secret)
			writeCertFiles(t, s.CertDir, test.files)

			require.NoError(t, s.Ensure(context.Background()))

			// the whole directory, because the CA key and a temporary file must not stay in it
			entries, err := os.ReadDir(s.CertDir)
			require.NoError(t, err)
			files := map[string]string{}
			for _, entry := range entries {
				content, err := os.ReadFile(filepath.Join(s.CertDir, entry.Name()))
				require.NoError(t, err)
				files[entry.Name()] = string(content)
				info, err := entry.Info()
				require.NoError(t, err)
				assert.Equal(t, os.FileMode(0600), info.Mode().Perm(), entry.Name())
			}
			assert.Equal(t, test.expFiles, files)
		})
	}
}

func TestCertSecretKeepsEqualFiles(t *testing.T) {
	s := newCertSecretWithDir(t, filledCertSecret("crt", "key"))
	writeCertFiles(t, s.CertDir, map[string]string{"tls.crt": "crt", "tls.key": "key"})
	stat := func(name string) os.FileInfo {
		info, err := os.Stat(filepath.Join(s.CertDir, name))
		require.NoError(t, err)
		return info
	}
	crt, key := stat("tls.crt"), stat("tls.key")

	require.NoError(t, s.Ensure(context.Background()))

	// a write replaces the file, and the server reads the certificate again after every change of a file
	assert.True(t, os.SameFile(crt, stat("tls.crt")))
	assert.True(t, os.SameFile(key, stat("tls.key")))
}

// a directory in the place of a file makes its write fail, which shows what was written before it
func TestCertSecretWritesKeyBeforeCertificate(t *testing.T) {
	t.Run("key is there when the certificate fails", func(t *testing.T) {
		s := newCertSecretWithDir(t, filledCertSecret("crt", "key"))
		require.NoError(t, os.Mkdir(filepath.Join(s.CertDir, "tls.crt"), 0700))

		err := s.Ensure(context.Background())

		assert.ErrorContains(t, err, "writing the webhook certificate to "+s.CertDir)
		key, err := os.ReadFile(filepath.Join(s.CertDir, "tls.key"))
		require.NoError(t, err)
		assert.Equal(t, "key", string(key))
	})
	t.Run("no certificate when the key fails", func(t *testing.T) {
		s := newCertSecretWithDir(t, filledCertSecret("crt", "key"))
		require.NoError(t, os.Mkdir(filepath.Join(s.CertDir, "tls.key"), 0700))

		err := s.Ensure(context.Background())

		assert.ErrorContains(t, err, "writing the webhook certificate to "+s.CertDir)
		assert.NoFileExists(t, filepath.Join(s.CertDir, "tls.crt"))
	})
}
