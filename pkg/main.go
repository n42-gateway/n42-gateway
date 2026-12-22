/*
Copyright 2025 The HAProxy Ingress Controller Authors.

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

package main

import (
	"flag"
	"log"
	"os"

	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
	"github.com/n42-gateway/n42-gateway/pkg/controller/launch"
	"github.com/n42-gateway/n42-gateway/pkg/controller/webhook/checker"
)

func main() {
	fs := flag.NewFlagSet("N42 Gateway", flag.ExitOnError)
	opt := config.NewOptions()
	opt.AddFlags(fs)
	err := fs.Parse(os.Args[1:])
	if err != nil {
		log.Fatalf("unable to parse command-line arguments: %s\n", err)
	}
	if err := config.ValidateMode(opt); err != nil {
		log.Fatalf("invalid command-line arguments: %s\n", err)
	}
	if opt.Mode == config.ModeWebhookChecker {
		// security: the checker runs without Kubernetes credentials, so it must not build the controller config, which calls the API server
		if err := checker.Run(ctrl.SetupSignalHandler(), opt); err != nil {
			log.Fatal(err.Error())
		}
		return
	}
	cfg, err := config.Create(opt)
	if err != nil {
		log.Fatalf("unable to parse static config: %s\n", err)
	}
	run := launch.Run
	if cfg.Mode == config.ModeWebhook {
		run = launch.RunWebhook
	}
	if err := run(cfg); err != nil {
		log.Fatal(err.Error())
	}
}
