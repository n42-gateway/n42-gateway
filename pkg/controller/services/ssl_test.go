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
	"crypto/sha1"
	"encoding/hex"
	"encoding/pem"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	api "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
)

func TestPlaceholderKeyInWebhookMode(t *testing.T) {
	for _, mode := range []string{config.ModeController, config.ModeWebhook} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			s := CreateSSLCerts(&config.Config{Mode: mode, DefaultDirCerts: dir, DefaultDirCACerts: dir})
			fakeCrt, _, err := s.createFakeCertAndCA()
			require.NoError(t, err)
			crt, key, err := s.createSelfSignedCert("real.local", nil, []string{"real.local"})
			require.NoError(t, err)
			secret := &api.Secret{
				ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "real"},
				Data:       map[string][]byte{api.TLSCertKey: crt, api.TLSPrivateKeyKey: key},
			}

			sslCert, err := s.getCertificate(secret)
			require.NoError(t, err)

			content, err := os.ReadFile(sslCert.PemFileName)
			require.NoError(t, err)
			fake, err := os.ReadFile(fakeCrt.Filename)
			require.NoError(t, err)
			assert.Equal(t, "real.local", sslCert.Certificate.Subject.CommonName)
			assert.Equal(t, pemSHA(crt, []byte{'\n'}, key), sslCert.PemSHA)
			if mode == config.ModeWebhook {
				assert.Equal(t, string(fake), string(content))
				assert.NotContains(t, string(content), string(key))
			} else {
				assert.Contains(t, string(content), string(key))
			}
		})
	}
}

func TestPlaceholderRequiredInWebhookMode(t *testing.T) {
	dir := t.TempDir()
	s := CreateSSLCerts(&config.Config{Mode: config.ModeWebhook, DefaultDirCerts: dir, DefaultDirCACerts: dir})
	crt, key, err := s.createSelfSignedCert("real.local", nil, []string{"real.local"})
	require.NoError(t, err)
	secret := &api.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "real"},
		Data:       map[string][]byte{api.TLSCertKey: crt, api.TLSPrivateKeyKey: key},
	}

	_, err = s.getCertificate(secret)

	assert.EqualError(t, err, "placeholder certificate is not created yet")
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, files)
}

func TestPlaceholderSecretsInWebhookMode(t *testing.T) {
	dir := t.TempDir()
	s := CreateSSLCerts(&config.Config{Mode: config.ModeWebhook, DefaultDirCerts: dir, DefaultDirCACerts: dir, DefaultDirCrl: dir})
	fakeCrt, _, err := s.createFakeCertAndCA()
	require.NoError(t, err)
	placeholder, err := os.ReadFile(fakeCrt.Filename)
	require.NoError(t, err)
	crt, key, err := s.createSelfSignedCert("real.local", nil, []string{"real.local"})
	require.NoError(t, err)
	_, otherKey, err := s.createSelfSignedCert("other.local", nil, nil)
	require.NoError(t, err)
	crl := pem.EncodeToMemory(&pem.Block{Type: "X509 CRL", Bytes: []byte("crl")})
	nl := []byte{'\n'}
	testCases := map[string]struct {
		data   map[string][]byte
		expErr string
		expPem []byte
		expCRL []byte
		expSHA string
	}{
		"mismatched-pair-is-rejected": {
			data:   map[string][]byte{api.TLSCertKey: crt, api.TLSPrivateKeyKey: otherKey},
			expErr: "private key does not match public key",
		},
		"ca-and-crl-stay-real": {
			data:   map[string][]byte{"ca.crt": crt, "ca.crl": crl},
			expPem: crt,
			expCRL: crl,
			expSHA: pemSHA(crt, crl),
		},
		"ca-in-the-tls-secret-holds-the-placeholder": {
			data:   map[string][]byte{api.TLSCertKey: crt, api.TLSPrivateKeyKey: key, "ca.crt": crt},
			expPem: placeholder,
			expSHA: pemSHA(crt, crt, nl, nl, key),
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			secret := &api.Secret{
				ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: name},
				Data:       test.data,
			}

			sslCert, err := s.getCertificate(secret)

			if test.expErr != "" {
				assert.ErrorContains(t, err, test.expErr)
				return
			}
			require.NoError(t, err)
			content, err := os.ReadFile(sslCert.PemFileName)
			require.NoError(t, err)
			assert.Equal(t, string(test.expPem), string(content))
			assert.Equal(t, sslCert.PemFileName, sslCert.CAFileName)
			assert.Equal(t, test.expSHA, sslCert.PemSHA)
			if test.expCRL == nil {
				assert.Empty(t, sslCert.CRLFileName)
				return
			}
			crlContent, err := os.ReadFile(sslCert.CRLFileName)
			require.NoError(t, err)
			assert.Equal(t, string(test.expCRL), string(crlContent))
		})
	}
}

func pemSHA(parts ...[]byte) string {
	sum := sha1.Sum(slices.Concat(parts...))
	return hex.EncodeToString(sum[:])
}
