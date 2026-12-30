package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/n42-gateway/n42-gateway/tests/framework"
	"github.com/n42-gateway/n42-gateway/tests/framework/options"
)

func TestIntegrationWebhook(t *testing.T) {
	t.Run("embedded", func(t *testing.T) {
		testWebhook(t, false)
	})
	t.Run("separate-haproxy", func(t *testing.T) {
		testWebhook(t, true)
	})
}

// every bad Ingress has its own Service, so its snippet is in a backend that no other Ingress uses
func badIngress(ing *networkingv1.Ingress, name string, svc *corev1.Service, snippet string) *networkingv1.Ingress {
	bad := ing.DeepCopy()
	bad.ResourceVersion = ""
	bad.Name = name
	bad.Spec.Rules[0].Host = name + ".local"
	bad.Spec.Rules[0].HTTP.Paths[0].Backend.Service.Name = svc.Name
	bad.Annotations[framework.AnnotationPrefix+"config-backend"] = snippet
	return bad
}

// the webhook reads its informer cache, which can be behind an object that the test has just created
func requireEventuallyDenied(t *testing.T, dryRun func() error) {
	t.Helper()
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		assert.ErrorContains(collect, dryRun(), "N42 Gateway rejected")
	}, framework.CommonTimeout, framework.WebhookPollInterval)
}

func testWebhook(t *testing.T, masterSocket bool) {
	ctx := context.Background()

	f := framework.NewFramework(ctx, t, options.CRDs("gateway-api-v151-v1-standard"))
	f.SkipWithoutWebhookSupport(t)
	httpServerPort := f.CreateHTTPServer(ctx, t, "webhook")
	f.StartController(ctx, t)
	// with Ignore a check that fails or runs out of time would pass as an allowed request
	f.StartWebhook(ctx, t, "Fail", masterSocket)
	cli := f.Client()

	svc := f.CreateService(ctx, t, httpServerPort)
	valid, _ := f.CreateIngress(ctx, t, svc)

	// none of the subtests is parallel: the last one stores an invalid object, which denies every later change

	t.Run("valid ingress is allowed", func(t *testing.T) {
		_, hostname := f.CreateIngress(ctx, t, svc, options.AddConfigKeyAnnotation("config-backend", "http-response set-header X-Valid 1"))
		res := f.Request(ctx, t, http.MethodGet, hostname, "/", options.ExpectResponseCode(http.StatusOK))
		assert.True(t, res.EchoResponse.Parsed)
		assert.Equal(t, "1", res.HTTPResponse.Header.Get("X-Valid"))
	})

	t.Run("invalid snippet is denied", func(t *testing.T) {
		badSvc := f.CreateService(ctx, t, httpServerPort)
		bad := badIngress(valid, "bad-create", badSvc, "bogus-keyword 1")
		requireEventuallyDenied(t, func() error {
			return cli.Create(ctx, bad.DeepCopy(), client.DryRunAll)
		})
		err := cli.Create(ctx, bad)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "N42 Gateway rejected Ingress default/bad-create: the HAProxy configuration would be invalid.")
		assert.Contains(t, err.Error(), "(from Ingress default/bad-create):")
		assert.Contains(t, err.Error(), "line: bogus-keyword 1")
		assert.Contains(t, err.Error(), "Nothing was changed.")
	})

	t.Run("broken TLS secret is allowed", func(t *testing.T) {
		secret := f.CreateSecret(ctx, t, map[string][]byte{
			corev1.TLSCertKey:       []byte("not a cert"),
			corev1.TLSPrivateKeyKey: []byte("not a key"),
		})
		_, _ = f.CreateIngress(ctx, t, svc, options.CustomTLS(secret.Name))
	})

	t.Run("invalid global configmap is denied", func(t *testing.T) {
		cm := corev1.ConfigMap{}
		err := cli.Get(ctx, framework.GlobalConfigMap, &cm)
		require.NoError(t, err)
		cm.Data["config-global"] = "bogus-global-keyword 1"
		err = cli.Update(ctx, &cm)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "N42 Gateway rejected ConfigMap "+framework.GlobalConfigMap.String())
		assert.Contains(t, err.Error(), "global (from ConfigMap "+framework.GlobalConfigMap.String()+"):")
		assert.Contains(t, err.Error(), "line: bogus-global-keyword 1")
	})

	t.Run("invalid snippet on a service used by an HTTPRoute is denied", func(t *testing.T) {
		gc := f.CreateGatewayClassV1(ctx, t)
		gw := f.CreateGatewayV1(ctx, t, gc)
		routeSvc := f.CreateService(ctx, t, httpServerPort)
		route, _ := f.CreateHTTPRouteV1(ctx, t, gw, routeSvc)
		err := cli.Get(ctx, client.ObjectKeyFromObject(routeSvc), routeSvc)
		require.NoError(t, err)
		if routeSvc.Annotations == nil {
			routeSvc.Annotations = map[string]string{}
		}
		routeSvc.Annotations[framework.AnnotationPrefix+"config-backend"] = "bogus-keyword 1"
		requireEventuallyDenied(t, func() error {
			return cli.Update(ctx, routeSvc.DeepCopy(), client.DryRunAll)
		})
		err = cli.Update(ctx, routeSvc)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "N42 Gateway rejected Service default/"+routeSvc.Name)
		assert.Contains(t, err.Error(), "(from HTTPRoute default/"+route.Name+", Service default/"+routeSvc.Name+"):")
		assert.Contains(t, err.Error(), "line: bogus-keyword 1")
		assert.Contains(t, err.Error(), "Nothing was changed.")
	})

	t.Run("delete that breaks another object is denied", func(t *testing.T) {
		targetSvc := f.CreateService(ctx, t, httpServerPort)
		target, _ := f.CreateIngress(ctx, t, targetSvc, options.CustomObject(func(o client.Object) {
			o.SetLabels(map[string]string{"delete": "collection"})
		}))
		backend := f.BackendID(t, targetSvc)
		userSvc := f.CreateService(ctx, t, httpServerPort)
		user, _ := f.CreateIngress(ctx, t, userSvc, options.AddConfigKeyAnnotation("config-backend",
			fmt.Sprintf("http-request deny if { nbsrv(%s) lt 0 }", backend)))
		requireEventuallyDenied(t, func() error {
			return cli.Delete(ctx, target, client.DryRunAll)
		})
		err := cli.Delete(ctx, target)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "N42 Gateway rejected Ingress default/"+target.Name)
		assert.Contains(t, err.Error(), "This error comes from Ingress default/"+user.Name+", not from Ingress default/"+target.Name+".")
		assert.NotContains(t, err.Error(), "line:")

		// the API server sends no name in the request for an object of a collection
		err = cli.DeleteAllOf(ctx, &networkingv1.Ingress{}, client.InNamespace(target.Namespace), client.MatchingLabels(target.Labels))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "N42 Gateway rejected Ingress default/"+target.Name)
	})

	t.Run("stored invalid object is named in the message", func(t *testing.T) {
		other, _ := f.CreateIngress(ctx, t, svc)
		f.DisableWebhook(ctx, t)
		storedSvc := f.CreateService(ctx, t, httpServerPort)
		stored := badIngress(valid, "stored-bad", storedSvc, "stored-bogus-keyword 1")
		err := cli.Create(ctx, stored)
		require.NoError(t, err)
		t.Cleanup(func() {
			assert.NoError(t, client.IgnoreNotFound(cli.Delete(ctx, stored)))
		})
		f.EnableWebhook(ctx, t)

		err = cli.Get(ctx, client.ObjectKeyFromObject(other), other)
		require.NoError(t, err)
		other.Annotations[framework.AnnotationPrefix+"timeout-server"] = "31s"
		requireEventuallyDenied(t, func() error {
			return cli.Update(ctx, other.DeepCopy(), client.DryRunAll)
		})
		err = cli.Update(ctx, other)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "N42 Gateway rejected Ingress default/"+other.Name)
		assert.Contains(t, err.Error(), "This error comes from Ingress default/stored-bad, not from Ingress default/"+other.Name+".")
		assert.NotContains(t, err.Error(), "line:")

		// every checked request is denied while stored-bad is invalid, so a request that passes was not checked
		t.Run("other class is not checked", func(t *testing.T) {
			_, _ = f.CreateIngress(ctx, t, svc, options.CustomObject(func(o client.Object) {
				o.GetAnnotations()["kubernetes.io/ingress.class"] = "other"
			}))
		})
		t.Run("unused secret is not checked", func(t *testing.T) {
			_ = f.CreateSecret(ctx, t, map[string][]byte{"key": []byte("value")})
		})

		err = cli.Get(ctx, client.ObjectKeyFromObject(stored), stored)
		require.NoError(t, err)
		delete(stored.Annotations, framework.AnnotationPrefix+"config-backend")
		err = cli.Update(ctx, stored)
		require.NoError(t, err)

		// it stores an invalid object too, so it must run last
		t.Run("stored invalid service of an HTTPRoute is named in the message", func(t *testing.T) {
			gc := f.CreateGatewayClassV1(ctx, t)
			gw := f.CreateGatewayV1(ctx, t, gc)
			routeSvc := f.CreateService(ctx, t, httpServerPort)
			route, _ := f.CreateHTTPRouteV1(ctx, t, gw, routeSvc)
			f.DisableWebhook(ctx, t)
			err := cli.Get(ctx, client.ObjectKeyFromObject(routeSvc), routeSvc)
			require.NoError(t, err)
			if routeSvc.Annotations == nil {
				routeSvc.Annotations = map[string]string{}
			}
			routeSvc.Annotations[framework.AnnotationPrefix+"config-backend"] = "stored-bogus-keyword 1"
			err = cli.Update(ctx, routeSvc)
			require.NoError(t, err)
			f.EnableWebhook(ctx, t)

			sources := "HTTPRoute default/" + route.Name + ", Service default/" + routeSvc.Name
			// the webhook cache can lag, and the controller can update the Ingress
			require.EventuallyWithT(t, func(collect *assert.CollectT) {
				if !assert.NoError(collect, cli.Get(ctx, client.ObjectKeyFromObject(other), other)) {
					return
				}
				other.Annotations[framework.AnnotationPrefix+"timeout-server"] = "32s"
				err = cli.Update(ctx, other, client.DryRunAll)
				assert.ErrorContains(collect, err, sources)
			}, framework.CommonTimeout, framework.WebhookPollInterval)
			assert.Contains(t, err.Error(), "N42 Gateway rejected Ingress default/"+other.Name)
			assert.Contains(t, err.Error(), "This error comes from "+sources+", not from Ingress default/"+other.Name+".")
			assert.NotContains(t, err.Error(), "line:")
		})
	})
}
