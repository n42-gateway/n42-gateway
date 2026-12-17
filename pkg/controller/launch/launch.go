/*
Copyright 2022 The N42 Gateway Authors.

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
	"fmt"

	api "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
	"github.com/n42-gateway/n42-gateway/pkg/controller/reconciler"
	"github.com/n42-gateway/n42-gateway/pkg/controller/services"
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

// cacheOptions also caches the controller namespace with --watch-namespaces,
// for the controller's own objects.
func cacheOptions(cfg *config.Config) cache.Options {
	opts := cache.Options{
		SyncPeriod:       cfg.ResyncPeriod,
		DefaultTransform: cache.TransformStripManagedFields(),
	}
	if len(cfg.WatchNamespaces) == 0 {
		return opts
	}
	// config requires POD_NAMESPACE, so no map is empty, which would mean all namespaces
	opts.DefaultNamespaces = namespaceConfig(cfg.WatchNamespaces...)
	withController := namespaceConfig(append([]string{cfg.ControllerPod.Namespace}, cfg.WatchNamespaces...)...)
	opts.ByObject = map[client.Object]cache.ByObject{
		&api.Pod{}:                   {Namespaces: withController},
		&api.Service{}:               {Namespaces: withController},
		&api.Secret{}:                {Namespaces: withController},
		&discoveryv1.EndpointSlice{}: {Namespaces: withController},
		// the same namespaces the startup RBAC check looks at
		&api.ConfigMap{}: {Namespaces: namespaceConfig(append([]string{cfg.ControllerPod.Namespace}, cfg.ConfigMapNamespaces...)...)},
	}
	return opts
}

func namespaceConfig(namespaces ...string) map[string]cache.Config {
	nsConfig := make(map[string]cache.Config, len(namespaces))
	for _, ns := range namespaces {
		if ns != "" {
			nsConfig[ns] = cache.Config{}
		}
	}
	return nsConfig
}
