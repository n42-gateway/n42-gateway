/*
Copyright 2022 The HAProxy Ingress Controller Authors.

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
	"context"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/go-logr/logr"
	"github.com/open-policy-agent/cert-controller/pkg/rotator"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/discovery"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"
	crwebhook "sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
	"github.com/n42-gateway/n42-gateway/pkg/controller/reconciler"
	"github.com/n42-gateway/n42-gateway/pkg/controller/services"
	"github.com/n42-gateway/n42-gateway/pkg/controller/webhook"
	webhookchecker "github.com/n42-gateway/n42-gateway/pkg/controller/webhook/checker"
)

// Run ...
func Run(cfg *config.Config) error {
	rootLogger := ctrl.Log
	launchLog := rootLogger.WithName("launch")
	ctx := cfg.RootContext

	launchLog.Info("configuring manager")
	mgr, err := ctrl.NewManager(cfg.KubeConfig, ctrl.Options{
		Logger:                  rootLogger.WithName("manager"),
		Scheme:                  cfg.Scheme,
		GracefulShutdownTimeout: cfg.ShutdownTimeout,
		HealthProbeBindAddress:  "0",
		Metrics: server.Options{
			BindAddress: "0",
		},
		Cache: cacheOptions(cfg),
	})
	if err != nil {
		return fmt.Errorf("unable to start manager: %w", err)
	}

	launchLog.Info("configuring services")
	services := &services.Services{
		Client: mgr.GetClient(),
		Config: cfg,
	}
	if err := services.SetupWithManager(ctx, mgr); err != nil {
		return fmt.Errorf("unable to create services: %w", err)
	}

	launchLog.Info("configuring ingress reconciler")
	ingress := &reconciler.IngressReconciler{
		Client:   mgr.GetClient(),
		Config:   cfg,
		Services: services,
	}
	if err := ingress.SetupWithManager(ctx, mgr); err != nil {
		return fmt.Errorf("unable to create controller: %w", err)
	}

	launchLog.Info("starting manager")
	if err := mgr.Start(ctx); err != nil {
		return fmt.Errorf("problem running manager: %w", err)
	}

	return nil
}

func RunWebhook(cfg *config.Config) error {
	if cfg.Mode != config.ModeWebhook {
		return fmt.Errorf("the webhook runs only with --mode=webhook")
	}
	rootLogger := ctrl.Log
	launchLog := rootLogger.WithName("launch")
	ctx := cfg.RootContext

	host, portStr, err := net.SplitHostPort(cfg.WebhookAddr)
	if err != nil {
		return fmt.Errorf("invalid --webhook-addr: %w", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return fmt.Errorf("invalid --webhook-addr port: %w", err)
	}
	// a negative port starts no server and zero picks another port, and the pod still gets ready
	if port < 1 || port > 65535 {
		return fmt.Errorf("invalid --webhook-addr port: %d is not between 1 and 65535", port)
	}
	if cfg.WebhookCertSecret != "" && cfg.WebhookNamespace == "" {
		return fmt.Errorf("POD_NAMESPACE envvar should be configured when --webhook-cert-secret is set")
	}

	dc, err := discovery.NewDiscoveryClientForConfig(cfg.KubeConfig)
	if err != nil {
		return fmt.Errorf("unable to create discovery client: %w", err)
	}
	if err := webhook.CheckServerVersion(dc); err != nil {
		return err
	}

	webhookServer := crwebhook.NewServer(crwebhook.Options{
		Host:    host,
		Port:    port,
		CertDir: cfg.WebhookCertDir,
	})
	certReady := make(chan struct{})
	if cfg.WebhookCertSecret != "" {
		webhookServer = &certWaitServer{Server: webhookServer, ready: certReady}
	}

	launchLog.Info("configuring webhook manager")
	mgr, err := ctrl.NewManager(cfg.KubeConfig, ctrl.Options{
		Logger:                  rootLogger.WithName("manager"),
		Scheme:                  cfg.Scheme,
		GracefulShutdownTimeout: cfg.ShutdownTimeout,
		HealthProbeBindAddress:  cfg.HealthzAddr,
		ReadinessEndpointName:   cfg.ReadyzURL,
		LivenessEndpointName:    cfg.HealthzURL,
		Metrics: server.Options{
			BindAddress: "0",
		},
		Cache:         cacheOptions(cfg),
		WebhookServer: webhookServer,
	})
	if err != nil {
		return fmt.Errorf("unable to start manager: %w", err)
	}

	if cfg.WebhookCertSecret != "" {
		launchLog.Info("configuring webhook certificate")
		if err := addCertRotator(ctx, mgr, cfg, certReady, rootLogger.WithName("certificate")); err != nil {
			return fmt.Errorf("unable to manage the webhook certificate: %w", err)
		}
	}

	launchLog.Info("configuring admission handler")
	// security: haproxy reads configuration built from requests, so it runs only in the sandbox behind this socket
	checker, err := services.NewConfigChecker(ctx, cfg, mgr.GetClient(), webhookchecker.NewClient(cfg.WebhookCheckerSocket))
	if err != nil {
		return fmt.Errorf("unable to create config checker: %w", err)
	}
	handler := &webhook.Handler{
		Checker:         checker,
		Timeout:         cfg.WebhookTimeout,
		FailurePolicy:   cfg.WebhookFailurePolicy,
		GlobalConfigMap: cfg.ConfigMapName,
		ConfigDir:       cfg.LocalFSPrefix + "/etc/haproxy",
		Log:             rootLogger.WithName("webhook"),
	}
	mgr.GetWebhookServer().Register(webhook.WebhookPath, &admission.Webhook{Handler: handler})
	// the warm-up checks through the handler, so it never renders at the same time as a request
	warmUp := &webhook.WarmUp{Checker: handler, Log: rootLogger.WithName("warm-up"), Interval: 2 * time.Second}
	if err := mgr.Add(warmUp); err != nil {
		return fmt.Errorf("unable to add warm-up: %w", err)
	}
	if err := mgr.AddHealthzCheck("ping", healthz.Ping); err != nil {
		return fmt.Errorf("unable to add health check: %w", err)
	}
	if err := mgr.AddReadyzCheck("webhook-server", mgr.GetWebhookServer().StartedChecker()); err != nil {
		return fmt.Errorf("unable to add ready check: %w", err)
	}
	if err := mgr.AddReadyzCheck("warm-up", warmUp.Ready); err != nil {
		return fmt.Errorf("unable to add ready check: %w", err)
	}

	launchLog.Info("starting webhook manager")
	if err := mgr.Start(ctx); err != nil {
		return fmt.Errorf("problem running manager: %w", err)
	}

	return nil
}

// the server fails to start without its certificate files, and the pod is ready only after the server starts
type certWaitServer struct {
	crwebhook.Server
	ready <-chan struct{}
}

func (s *certWaitServer) Start(ctx context.Context) error {
	select {
	case <-s.ready:
		return s.Server.Start(ctx)
	case <-ctx.Done():
		return nil
	}
}

func addCertRotator(ctx context.Context, mgr ctrl.Manager, cfg *config.Config, ready chan struct{}, log logr.Logger) error {
	// the client of the manager reads a cache that starts later and that can leave out the namespace of the pod
	cli, err := client.New(mgr.GetConfig(), client.Options{Scheme: mgr.GetScheme()})
	if err != nil {
		return err
	}
	key := types.NamespacedName{Namespace: cfg.WebhookNamespace, Name: cfg.WebhookCertSecret}
	// security: the webhook writes only its certificate, here and in the rotator, and never because of an admission request
	secret := &webhook.CertSecret{
		Client:        cli,
		Key:           key,
		Configuration: cfg.WebhookConfiguration,
		CertDir:       cfg.WebhookCertDir,
		Interval:      time.Minute,
		Log:           log,
	}
	// the rotator stops the webhook when it finds no Secret at its start
	if err := secret.Ensure(ctx); err != nil {
		return err
	}
	if err := secret.SetupWithManager(ctx, mgr); err != nil {
		return err
	}
	return rotator.AddRotator(mgr, webhook.NewCertRotator(key, cfg.WebhookConfiguration, cfg.WebhookService, cfg.WebhookCertDir, ready))
}

func cacheOptions(cfg *config.Config) cache.Options {
	var defaultNamespaces map[string]cache.Config
	if cfg.WatchNamespace != "" {
		defaultNamespaces = map[string]cache.Config{cfg.WatchNamespace: {}}
	}
	return cache.Options{
		SyncPeriod:        cfg.ResyncPeriod,
		DefaultNamespaces: defaultNamespaces,
		DefaultTransform:  cache.TransformStripManagedFields(),
	}
}
