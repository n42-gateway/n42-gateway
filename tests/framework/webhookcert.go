package framework

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"testing"

	"github.com/open-policy-agent/cert-controller/pkg/rotator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"

	ctrlconfig "github.com/n42-gateway/n42-gateway/pkg/controller/config"
	"github.com/n42-gateway/n42-gateway/pkg/controller/webhook"
)

const (
	WebhookConfigName  = webhookConfigName
	WebhookServiceName = "n42-gateway-webhook"
)

var WebhookCertSecret = types.NamespacedName{Namespace: GlobalConfigMap.Namespace, Name: webhookConfigName + "-tls"}

// StartController must run first: it also sets the POD_NAMESPACE of the certificate Secret
func (f *framework) StartWebhookWithOwnCertificate(ctx context.Context, t *testing.T, failurePolicy string) (addr string) {
	t.Log("starting webhook with its own certificate")

	port := RandomPort()
	opt := f.webhookOptions(t, failurePolicy, false)
	opt.WebhookAddr = net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port)))
	opt.WebhookCertDir = t.TempDir()
	opt.WebhookCertSecret = WebhookCertSecret.Name
	opt.WebhookConfiguration = webhookConfigName
	opt.WebhookService = WebhookServiceName

	// the API server connects to the external name, and still wants a certificate for the DNS name of the Service
	svc := corev1.Service{}
	svc.Namespace = WebhookCertSecret.Namespace
	svc.Name = WebhookServiceName
	svc.Spec.Type = corev1.ServiceTypeExternalName
	svc.Spec.ExternalName = "localhost"
	err := f.cli.Create(ctx, &svc)
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, f.cli.Delete(ctx, &svc))
	})

	f.CreateWebhookConfigWithoutCA(ctx, t, admissionregistrationv1.WebhookClientConfig{
		Service: &admissionregistrationv1.ServiceReference{
			Namespace: svc.Namespace,
			Name:      svc.Name,
			Path:      ptr.To(webhook.WebhookPath),
			Port:      ptr.To(port),
		},
	}, failurePolicy)
	f.runWebhook(ctx, t, opt)
	f.waitWebhookCalls(ctx, t)
	return opt.WebhookAddr
}

// the webhook configuration owns the Secret and gets the CA, so it must exist before the webhook starts
func (f *framework) CreateWebhookConfigWithoutCA(ctx context.Context, t *testing.T, clientConfig admissionregistrationv1.WebhookClientConfig, failurePolicy string) {
	f.webhookConfig = webhook.NewValidatingWebhookConfiguration(
		webhookConfigName,
		clientConfig,
		admissionregistrationv1.FailurePolicyType(failurePolicy),
		int32(ctrlconfig.NewOptions().WebhookTimeout.Seconds()),
		"",
		// with Fail the webhook could not write its own Secret before it serves
		WebhookCertSecret.Namespace+"/"+webhookConfigName+"-",
	)
	f.createWebhookConfig(ctx, t)
}

// only the certificate part of each replica runs, because a whole webhook needs its own ports and directories
func (f *framework) StartCertRotators(ctx context.Context, t *testing.T, certDirs ...string) []chan struct{} {
	// no controller configures the log here, and the log of the rotators shows how the replicas agree
	ctrl.SetLogger(klog.NewKlogr())
	runCtx, cancel := context.WithCancel(ctx)
	// a failed require below skips the cleanup that waits for the managers
	t.Cleanup(cancel)
	var managers []ctrl.Manager
	var ready []chan struct{}
	for i, certDir := range certDirs {
		mgr, err := ctrl.NewManager(f.config, ctrl.Options{
			Scheme:                 f.scheme,
			HealthProbeBindAddress: "0",
			Metrics:                server.Options{BindAddress: "0"},
		})
		require.NoError(t, err)
		secret := &webhook.CertSecret{
			Client:        f.cli,
			Key:           WebhookCertSecret,
			Configuration: webhookConfigName,
			CertDir:       certDir,
			Interval:      CommonInterval,
			Log:           ctrl.Log.WithName(fmt.Sprintf("certificate-%d", i)),
		}
		require.NoError(t, secret.Ensure(ctx))
		require.NoError(t, secret.SetupWithManager(ctx, mgr))
		certReady := make(chan struct{})
		cr := webhook.NewCertRotator(WebhookCertSecret, webhookConfigName, WebhookServiceName, certDir, certReady)
		// controller-runtime accepts a controller name only one time in a process
		cr.ControllerName = fmt.Sprintf("cert-rotator-%d", i)
		require.NoError(t, rotator.AddRotator(mgr, cr))
		managers = append(managers, mgr)
		ready = append(ready, certReady)
	}
	done := make(chan bool, len(managers))
	// the replicas start together, so that they make the first certificate at the same time
	for _, mgr := range managers {
		go func() {
			assert.NoError(t, mgr.Start(runCtx))
			done <- true
		}()
	}
	t.Cleanup(func() {
		cancel()
		for range managers {
			<-done
		}
	})
	return ready
}
