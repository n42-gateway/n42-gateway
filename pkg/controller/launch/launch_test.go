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

package launch

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
)

func TestRunWebhookOnlyInWebhookMode(t *testing.T) {
	for _, mode := range []string{config.ModeController, config.ModeWebhookChecker} {
		t.Run(mode, func(t *testing.T) {
			err := RunWebhook(&config.Config{Mode: mode, WebhookAddr: ":8443"})
			assert.EqualError(t, err, "the webhook runs only with --mode=webhook")
		})
	}
}

func TestRunWebhookInvalidAddr(t *testing.T) {
	testCases := map[string]struct {
		addr   string
		expErr string
	}{
		"no port": {
			addr:   "localhost",
			expErr: "invalid --webhook-addr: address localhost: missing port in address",
		},
		"port is a name": {
			addr:   ":https",
			expErr: `invalid --webhook-addr port: strconv.Atoi: parsing "https": invalid syntax`,
		},
		"negative port": {
			addr:   ":-1",
			expErr: "invalid --webhook-addr port: -1 is not between 1 and 65535",
		},
		"port zero": {
			addr:   ":0",
			expErr: "invalid --webhook-addr port: 0 is not between 1 and 65535",
		},
		"port above the range": {
			addr:   ":65536",
			expErr: "invalid --webhook-addr port: 65536 is not between 1 and 65535",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			err := RunWebhook(&config.Config{Mode: config.ModeWebhook, WebhookAddr: test.addr})
			assert.EqualError(t, err, test.expErr)
		})
	}
}
