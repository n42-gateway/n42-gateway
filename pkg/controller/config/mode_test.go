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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestValidateMode(t *testing.T) {
	testCases := map[string]struct {
		change func(opt *Options)
		expErr string
	}{
		"defaults": {
			change: func(opt *Options) {},
		},
		"webhook": {
			change: func(opt *Options) { opt.Mode = ModeWebhook },
		},
		"webhook-checker": {
			change: func(opt *Options) { opt.Mode = ModeWebhookChecker },
		},
		"unknown mode": {
			change: func(opt *Options) { opt.Mode = "checker" },
			expErr: "unsupported --mode 'checker', use controller, webhook or webhook-checker",
		},
		"fail policy": {
			change: func(opt *Options) { opt.WebhookFailurePolicy = "Fail" },
		},
		"unknown policy": {
			change: func(opt *Options) { opt.WebhookFailurePolicy = "ignore" },
			expErr: "unsupported --webhook-failure-policy 'ignore', use Ignore or Fail",
		},
		"timeout too short": {
			change: func(opt *Options) { opt.WebhookTimeout = 500 * time.Millisecond },
			expErr: "--webhook-timeout must be between 1s and 30s, found 500ms",
		},
		"timeout too long": {
			change: func(opt *Options) { opt.WebhookTimeout = 31 * time.Second },
			expErr: "--webhook-timeout must be between 1s and 30s, found 31s",
		},
		"own certificate": {
			change: func(opt *Options) {
				opt.Mode = ModeWebhook
				opt.WebhookCertSecret = "webhook-tls"
				opt.WebhookConfiguration = "webhook"
				opt.WebhookService = "webhook"
			},
		},
		"configuration and service without a certificate secret": {
			change: func(opt *Options) {
				opt.Mode = ModeWebhook
				opt.WebhookConfiguration = "webhook"
				opt.WebhookService = "webhook"
			},
		},
		"certificate secret in controller mode": {
			change: func(opt *Options) { opt.WebhookCertSecret = "webhook-tls" },
			expErr: "--webhook-cert-secret, --webhook-configuration and --webhook-service are only supported with --mode=webhook",
		},
		"configuration in webhook-checker mode": {
			change: func(opt *Options) {
				opt.Mode = ModeWebhookChecker
				opt.WebhookConfiguration = "webhook"
			},
			expErr: "--webhook-cert-secret, --webhook-configuration and --webhook-service are only supported with --mode=webhook",
		},
		"service in controller mode": {
			change: func(opt *Options) { opt.WebhookService = "webhook" },
			expErr: "--webhook-cert-secret, --webhook-configuration and --webhook-service are only supported with --mode=webhook",
		},
		"certificate secret without a configuration": {
			change: func(opt *Options) {
				opt.Mode = ModeWebhook
				opt.WebhookCertSecret = "webhook-tls"
				opt.WebhookService = "webhook"
			},
			expErr: "--webhook-configuration and --webhook-service are required when --webhook-cert-secret is set",
		},
		"certificate secret without a service": {
			change: func(opt *Options) {
				opt.Mode = ModeWebhook
				opt.WebhookCertSecret = "webhook-tls"
				opt.WebhookConfiguration = "webhook"
			},
			expErr: "--webhook-configuration and --webhook-service are required when --webhook-cert-secret is set",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			opt := NewOptions()
			test.change(opt)
			err := ValidateMode(opt)
			if test.expErr == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, test.expErr)
			}
		})
	}
}
