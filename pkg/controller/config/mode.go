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

package config

import (
	"fmt"
	"time"
)

const (
	ModeController     = "controller"
	ModeWebhook        = "webhook"
	ModeWebhookChecker = "webhook-checker"
)

func ValidateMode(opt *Options) error {
	switch opt.Mode {
	case ModeController, ModeWebhook, ModeWebhookChecker:
	default:
		return fmt.Errorf("unsupported --mode '%s', use controller, webhook or webhook-checker", opt.Mode)
	}
	switch opt.WebhookFailurePolicy {
	case "Ignore", "Fail":
	default:
		return fmt.Errorf("unsupported --webhook-failure-policy '%s', use Ignore or Fail", opt.WebhookFailurePolicy)
	}
	// the Kubernetes limits of timeoutSeconds in a webhook configuration
	if opt.WebhookTimeout < time.Second || opt.WebhookTimeout > 30*time.Second {
		return fmt.Errorf("--webhook-timeout must be between 1s and 30s, found %s", opt.WebhookTimeout)
	}
	if opt.Mode != ModeWebhook && (opt.WebhookCertSecret != "" || opt.WebhookConfiguration != "" || opt.WebhookService != "") {
		return fmt.Errorf("--webhook-cert-secret, --webhook-configuration and --webhook-service are only supported with --mode=webhook")
	}
	if opt.WebhookCertSecret != "" && (opt.WebhookConfiguration == "" || opt.WebhookService == "") {
		return fmt.Errorf("--webhook-configuration and --webhook-service are required when --webhook-cert-secret is set")
	}
	return nil
}
