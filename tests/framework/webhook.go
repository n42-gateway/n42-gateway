package framework

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/tools/cache"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	ctrlconfig "github.com/n42-gateway/n42-gateway/pkg/controller/config"
	"github.com/n42-gateway/n42-gateway/pkg/controller/launch"
	"github.com/n42-gateway/n42-gateway/pkg/controller/webhook"
	"github.com/n42-gateway/n42-gateway/pkg/controller/webhook/checker"
	"github.com/n42-gateway/n42-gateway/pkg/haproxy"
)

const (
	TestPortWebhookHealthz = 28082
	// a webhook call takes milliseconds, so a wait with CommonInterval would mostly sleep
	WebhookPollInterval = 200 * time.Millisecond

	webhookConfigName    = "n42-gateway-webhook"
	haproxySocketPathMax = 97
)

// follows TMPDIR, and the name is short because haproxy accepts at most 97 characters in the path of a socket
var WebhookLocalFSPrefix = filepath.Join(os.TempDir(), "n42-webhook")

// the CI also runs the oldest Kubernetes that the controller supports, and the webhook needs a newer one
func (f *framework) SkipWithoutWebhookSupport(t *testing.T) {
	dc, err := discovery.NewDiscoveryClientForConfig(f.config)
	require.NoError(t, err)
	err = webhook.CheckServerVersion(dc)
	if errors.Is(err, webhook.ErrServerTooOld) {
		t.Skip(err.Error())
	}
	require.NoError(t, err)
}

// StartController must run first: it creates the global ConfigMap and the publish Service that the webhook reads
func (f *framework) StartWebhook(ctx context.Context, t *testing.T, failurePolicy string, masterSocket bool) {
	t.Log("starting webhook")

	wio := &envtest.WebhookInstallOptions{}
	err := wio.PrepWithoutInstalling()
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, wio.Cleanup())
	})

	opt := f.webhookOptions(t, failurePolicy, masterSocket)
	opt.WebhookAddr = net.JoinHostPort(wio.LocalServingHost, strconv.Itoa(wio.LocalServingPort))
	opt.WebhookCertDir = wio.LocalServingCertDir
	f.runWebhook(ctx, t, opt)

	url := fmt.Sprintf("https://%s%s", opt.WebhookAddr, webhook.WebhookPath)
	f.webhookConfig = webhook.NewValidatingWebhookConfiguration(
		webhookConfigName,
		admissionregistrationv1.WebhookClientConfig{URL: &url, CABundle: wio.LocalServingCAData},
		admissionregistrationv1.FailurePolicyType(failurePolicy),
		int32(opt.WebhookTimeout.Seconds()),
		"",
		"",
	)
	f.EnableWebhook(ctx, t)
}

func (f *framework) webhookOptions(t *testing.T, failurePolicy string, masterSocket bool) *ctrlconfig.Options {
	// with a longer path every check fails, and the haproxy error does not point at TMPDIR
	adminSocket := WebhookLocalFSPrefix + "/var/run/haproxy/admin.sock"
	require.LessOrEqualf(t, len(adminSocket), haproxySocketPathMax,
		"haproxy accepts at most %d characters in the path of a socket, use a shorter TMPDIR: %s", haproxySocketPathMax, adminSocket)

	err := os.RemoveAll(WebhookLocalFSPrefix)
	require.NoError(t, err)
	copyLuaScripts(t, WebhookLocalFSPrefix)

	opt := ctrlconfig.NewOptions()
	opt.MasterWorker = true
	opt.LocalFSPrefix = WebhookLocalFSPrefix
	opt.PublishService = PublishSvcName
	opt.ConfigMap = GlobalConfigMap.String()
	opt.IPMode = "v4"
	if f.optOverride != nil {
		f.optOverride(opt)
	}
	opt.Mode = ctrlconfig.ModeWebhook
	opt.HealthzAddr = fmt.Sprintf("127.0.0.1:%d", TestPortWebhookHealthz)
	opt.WebhookCheckerSocket = filepath.Join(WebhookLocalFSPrefix, "checker.sock")
	opt.WebhookFailurePolicy = failurePolicy
	if masterSocket {
		// the webhook only renders the configuration of a separate haproxy container, it never connects to this socket
		opt.MasterSocket = WebhookLocalFSPrefix + "/var/run/haproxy/master.sock"
	}
	return opt
}

func (f *framework) runWebhook(ctx context.Context, t *testing.T, opt *ctrlconfig.Options) {
	runCtx, cancel := context.WithCancel(ctx)
	// a failed require below skips the cleanup that waits for the webhook
	t.Cleanup(cancel)
	checkerDone := make(chan error, 1)
	go func() {
		checkerDone <- checker.Serve(runCtx, opt.WebhookCheckerSocket, WebhookLocalFSPrefix+"/etc/haproxy", haproxy.RunHAProxyCheck)
	}()

	cfg, err := ctrlconfig.CreateWithConfig(runCtx, f.config, opt)
	require.NoError(t, err)

	done := make(chan bool)
	go func() {
		err := launch.RunWebhook(cfg)
		assert.NoError(t, err)
		done <- true
	}()

	t.Cleanup(func() {
		cancel()
		<-done
		assert.NoError(t, <-checkerDone)
	})

	t.Log("waiting for the webhook to be ready")
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		res, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d%s", TestPortWebhookHealthz, opt.ReadyzURL))
		if !assert.NoError(collect, err) {
			return
		}
		_ = res.Body.Close()
		assert.Equal(collect, http.StatusOK, res.StatusCode)
	}, CommonTimeout, WebhookPollInterval)
}

func (f *framework) EnableWebhook(ctx context.Context, t *testing.T) {
	t.Log("enabling webhook")

	f.createWebhookConfig(ctx, t)
	f.waitWebhookCalls(ctx, t)
}

func (f *framework) createWebhookConfig(ctx context.Context, t *testing.T) {
	err := f.cli.Create(ctx, f.webhookConfig.DeepCopy())
	require.NoError(t, err)

	t.Cleanup(func() {
		config := admissionregistrationv1.ValidatingWebhookConfiguration{}
		config.Name = webhookConfigName
		err := f.cli.Delete(ctx, &config)
		assert.NoError(t, client.IgnoreNotFound(err))
	})
}

func (f *framework) waitWebhookCalls(ctx context.Context, t *testing.T) {
	// the API server starts to call a new webhook some time after its configuration is created
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		// with the Fail policy a webhook that cannot be called also gives an error
		assert.ErrorContains(collect, f.cli.Create(ctx, f.webhookProbe(), client.DryRunAll), "N42 Gateway rejected")
	}, CommonTimeout, WebhookPollInterval)
}

func (f *framework) DisableWebhook(ctx context.Context, t *testing.T) {
	t.Log("disabling webhook")

	config := admissionregistrationv1.ValidatingWebhookConfiguration{}
	config.Name = webhookConfigName
	err := f.cli.Delete(ctx, &config)
	require.NoError(t, err)

	// the API server stops to call a webhook some time after its configuration is deleted
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		assert.NoError(collect, f.cli.Create(ctx, f.webhookProbe(), client.DryRunAll))
	}, CommonTimeout, WebhookPollInterval)
}

// invalid on purpose: its dry-run create fails only while the API server calls the webhook
func (f *framework) webhookProbe() *networking.Ingress {
	_, svcName, _ := cache.SplitMetaNamespaceKey(PublishSvcName)
	return &networking.Ingress{
		ObjectMeta: v1.ObjectMeta{
			Namespace: "default",
			Name:      "webhook-probe",
			Annotations: map[string]string{
				"kubernetes.io/ingress.class":       "n42",
				AnnotationPrefix + "config-backend": "webhook-probe-bogus-keyword 1",
			},
		},
		Spec: networking.IngressSpec{
			Rules: []networking.IngressRule{{
				Host: "webhook-probe.local",
				IngressRuleValue: networking.IngressRuleValue{
					HTTP: &networking.HTTPIngressRuleValue{
						Paths: []networking.HTTPIngressPath{{
							Path:     "/",
							PathType: ptr.To(networking.PathTypePrefix),
							Backend: networking.IngressBackend{
								Service: &networking.IngressServiceBackend{
									Name: svcName,
									Port: networking.ServiceBackendPort{Number: 80},
								},
							},
						}},
					},
				},
			}},
		},
	}
}

func (f *framework) BackendID(t *testing.T, svc *corev1.Service) string {
	backendRegex := regexp.MustCompile(fmt.Sprintf(`(?m)^backend (%s_%s_\S+)$`, regexp.QuoteMeta(svc.Namespace), regexp.QuoteMeta(svc.Name)))
	var id string
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		config, err := os.ReadFile(LocalFSPrefix + "/etc/haproxy/haproxy.cfg")
		if !assert.NoError(collect, err) {
			return
		}
		match := backendRegex.FindSubmatch(config)
		if assert.NotNil(collect, match, "backend of service %s/%s not found", svc.Namespace, svc.Name) {
			id = string(match[1])
		}
	}, CommonTimeout, WebhookPollInterval)
	return id
}
