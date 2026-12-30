package integration_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/n42-gateway/n42-gateway/tests/framework"
)

func webhookCABundle(ctx context.Context, t require.TestingT, cli client.Client) (uid types.UID, caBundle []byte) {
	config := admissionregistrationv1.ValidatingWebhookConfiguration{}
	err := cli.Get(ctx, types.NamespacedName{Name: framework.WebhookConfigName}, &config)
	require.NoError(t, err)
	require.Len(t, config.Webhooks, 1)
	return config.UID, config.Webhooks[0].ClientConfig.CABundle
}

func TestIntegrationWebhookCertificate(t *testing.T) {
	ctx := context.Background()

	f := framework.NewFramework(ctx, t)
	f.SkipWithoutWebhookSupport(t)
	httpServerPort := f.CreateHTTPServer(ctx, t, "webhook-cert")
	f.StartController(ctx, t)
	// with Fail the API server passes no request that the webhook did not answer over TLS
	addr := f.StartWebhookWithOwnCertificate(ctx, t, "Fail")
	cli := f.Client()

	secret := corev1.Secret{}
	err := cli.Get(ctx, framework.WebhookCertSecret, &secret)
	require.NoError(t, err)
	assert.Equal(t, corev1.SecretTypeOpaque, secret.Type)
	for _, key := range []string{"ca.crt", "tls.crt", "tls.key"} {
		assert.NotEmpty(t, secret.Data[key], key)
	}
	uid, caBundle := webhookCABundle(ctx, t, cli)
	require.Len(t, secret.OwnerReferences, 1)
	assert.Equal(t, "ValidatingWebhookConfiguration", secret.OwnerReferences[0].Kind)
	assert.Equal(t, framework.WebhookConfigName, secret.OwnerReferences[0].Name)
	assert.Equal(t, uid, secret.OwnerReferences[0].UID)
	assert.Equal(t, secret.Data["ca.crt"], caBundle)

	roots := x509.NewCertPool()
	require.True(t, roots.AppendCertsFromPEM(caBundle))
	service := framework.WebhookServiceName + "." + framework.WebhookCertSecret.Namespace + ".svc"
	for _, name := range []string{service, service + ".cluster.local"} {
		conn, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: roots, ServerName: name})
		if assert.NoError(t, err, name) {
			assert.NoError(t, conn.Close())
		}
	}

	svc := f.CreateService(ctx, t, httpServerPort)
	valid, _ := f.CreateIngress(ctx, t, svc)
	badSvc := f.CreateService(ctx, t, httpServerPort)
	err = cli.Create(ctx, badIngress(valid, "bad-create", badSvc, "bogus-keyword 1"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "N42 Gateway rejected Ingress default/bad-create: the HAProxy configuration would be invalid.")

	t.Run("new CA reaches the server without a restart", func(t *testing.T) {
		// the rotator makes a new CA for a Secret without one, as it does after a delete of the Secret
		secret.Data = nil
		err := cli.Update(ctx, &secret)
		require.NoError(t, err)
		start := time.Now()
		require.EventuallyWithT(t, func(collect *assert.CollectT) {
			_, newCABundle := webhookCABundle(ctx, collect, cli)
			if !assert.NotEmpty(collect, newCABundle) || !assert.NotEqual(collect, caBundle, newCABundle) {
				return
			}
			roots := x509.NewCertPool()
			if !assert.True(collect, roots.AppendCertsFromPEM(newCABundle)) {
				return
			}
			conn, err := tls.Dial("tcp", addr, &tls.Config{RootCAs: roots, ServerName: service})
			if assert.NoError(collect, err) {
				assert.NoError(collect, conn.Close())
			}
		}, framework.CommonTimeout, 100*time.Millisecond)
		t.Logf("the server had the certificate of the new CA after %s", time.Since(start).Round(100*time.Millisecond))

		require.EventuallyWithT(t, func(collect *assert.CollectT) {
			err := cli.Create(ctx, badIngress(valid, "bad-create", badSvc, "bogus-keyword 1"))
			assert.ErrorContains(collect, err, "N42 Gateway rejected Ingress default/bad-create")
		}, framework.CommonTimeout, framework.WebhookPollInterval)
	})
}

// a watch, because a read of the Secret can miss a CA that another replica replaces at once
func watchCAs(ctx context.Context, t *testing.T, cli client.WithWatch) func() [][]byte {
	watcher, err := cli.Watch(ctx, &corev1.SecretList{},
		client.InNamespace(framework.WebhookCertSecret.Namespace),
		client.MatchingFields{"metadata.name": framework.WebhookCertSecret.Name})
	require.NoError(t, err)
	t.Cleanup(watcher.Stop)
	var mu sync.Mutex
	var cas [][]byte
	go func() {
		for event := range watcher.ResultChan() {
			secret, isSecret := event.Object.(*corev1.Secret)
			if !isSecret {
				continue
			}
			ca := secret.Data["ca.crt"]
			mu.Lock()
			if len(ca) > 0 && (len(cas) == 0 || string(cas[len(cas)-1]) != string(ca)) {
				cas = append(cas, ca)
			}
			mu.Unlock()
		}
	}()
	return func() [][]byte {
		mu.Lock()
		defer mu.Unlock()
		return append([][]byte{}, cas...)
	}
}

func TestIntegrationWebhookCertificateReplicas(t *testing.T) {
	ctx := context.Background()

	f := framework.NewFramework(ctx, t)
	f.SkipWithoutWebhookSupport(t)
	cli := f.Client()
	// no webhook serves in this test, and with Ignore the API server passes what it cannot send
	f.CreateWebhookConfigWithoutCA(ctx, t, admissionregistrationv1.WebhookClientConfig{URL: ptr.To("https://127.0.0.1:1/")}, "Ignore")
	cas := watchCAs(ctx, t, cli)

	certDirs := []string{t.TempDir(), t.TempDir(), t.TempDir()}
	ready := f.StartCertRotators(ctx, t, certDirs...)
	for i, replica := range ready {
		select {
		case <-replica:
		case <-time.After(framework.CommonTimeout):
			require.Failf(t, "the certificate is not ready", "replica %d", i)
		}
	}

	// the replicas have no leader, so only the conflict of an update keeps a late replica from writing a second CA
	requireOneCA := func(t *testing.T, count int) {
		t.Helper()
		require.EventuallyWithT(t, func(collect *assert.CollectT) {
			secret := corev1.Secret{}
			if !assert.NoError(collect, cli.Get(ctx, framework.WebhookCertSecret, &secret)) {
				return
			}
			found := cas()
			if !assert.Len(collect, found, count) {
				return
			}
			assert.Equal(collect, found[count-1], secret.Data["ca.crt"])
			_, caBundle := webhookCABundle(ctx, collect, cli)
			assert.Equal(collect, secret.Data["ca.crt"], caBundle)
			for _, dir := range certDirs {
				crt, err := os.ReadFile(filepath.Join(dir, "tls.crt"))
				assert.NoError(collect, err)
				assert.Equal(collect, secret.Data["tls.crt"], crt)
			}
		}, framework.CommonTimeout, framework.WebhookPollInterval)
		require.Never(t, func() bool {
			return len(cas()) != count
		}, 5*time.Second, 200*time.Millisecond)
	}
	requireOneCA(t, 1)

	t.Run("deleted secret comes back with a new CA", func(t *testing.T) {
		secret := corev1.Secret{}
		secret.Namespace = framework.WebhookCertSecret.Namespace
		secret.Name = framework.WebhookCertSecret.Name
		err := cli.Delete(ctx, &secret)
		require.NoError(t, err)
		requireOneCA(t, 2)
	})
}
