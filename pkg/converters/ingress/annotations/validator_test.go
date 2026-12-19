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

package annotations

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ingtypes "github.com/n42-gateway/n42-gateway/pkg/converters/ingress/types"
	types_helper "github.com/n42-gateway/n42-gateway/pkg/types/helper_test"
)

func TestValidators(t *testing.T) {
	testCases := map[string]struct {
		key        string
		value      string
		expValue   string
		expOK      bool
		expLogging string
	}{
		ingtypes.BackCorsMaxAge + " positive": {
			key:      ingtypes.BackCorsMaxAge,
			value:    "600",
			expValue: "600",
			expOK:    true,
		},
		ingtypes.BackCorsMaxAge + " zero disables the preflight cache": {
			key:      ingtypes.BackCorsMaxAge,
			value:    "0",
			expValue: "0",
			expOK:    true,
		},
		ingtypes.BackCorsMaxAge + " with plus sign is normalized": {
			key:      ingtypes.BackCorsMaxAge,
			value:    "+5",
			expValue: "5",
			expOK:    true,
		},
		ingtypes.BackCorsMaxAge + " with leading zeros is normalized": {
			key:      ingtypes.BackCorsMaxAge,
			value:    "007",
			expValue: "7",
			expOK:    true,
		},
		ingtypes.BackCorsMaxAge + " negative": {
			key:        ingtypes.BackCorsMaxAge,
			value:      "-1",
			expLogging: "WARN ignoring invalid cors max age on ingress 'default/ing': -1",
		},
		ingtypes.BackCorsMaxAge + " out of range": {
			key:        ingtypes.BackCorsMaxAge,
			value:      "99999999999999999999",
			expLogging: "WARN ignoring invalid cors max age on ingress 'default/ing': 99999999999999999999",
		},
		ingtypes.BackCorsMaxAge + " not a number": {
			key:        ingtypes.BackCorsMaxAge,
			value:      "abc",
			expLogging: "WARN ignoring invalid cors max age on ingress 'default/ing': abc",
		},
		ingtypes.BackCorsMaxAge + " decimal": {
			key:        ingtypes.BackCorsMaxAge,
			value:      "1.5",
			expLogging: "WARN ignoring invalid cors max age on ingress 'default/ing': 1.5",
		},
		ingtypes.BackCorsMaxAge + " empty": {
			key:        ingtypes.BackCorsMaxAge,
			value:      "",
			expLogging: "WARN ignoring invalid cors max age on ingress 'default/ing': ",
		},

		ingtypes.BackHSTS + " true": {
			key:      ingtypes.BackHSTS,
			value:    "true",
			expValue: "true",
			expOK:    true,
		},
		ingtypes.BackHSTS + " false": {
			key:      ingtypes.BackHSTS,
			value:    "false",
			expValue: "false",
			expOK:    true,
		},
		ingtypes.BackHSTS + " 1 is normalized": {
			key:      ingtypes.BackHSTS,
			value:    "1",
			expValue: "true",
			expOK:    true,
		},
		ingtypes.BackHSTS + " uppercase is normalized": {
			key:      ingtypes.BackHSTS,
			value:    "FALSE",
			expValue: "false",
			expOK:    true,
		},
		ingtypes.BackHSTS + " invalid": {
			key:        ingtypes.BackHSTS,
			value:      "yes",
			expLogging: "WARN ignoring invalid bool expression on ingress 'default/ing' key 'hsts': yes",
		},
		ingtypes.BackHSTS + " empty": {
			key:        ingtypes.BackHSTS,
			value:      "",
			expLogging: "WARN ignoring invalid bool expression on ingress 'default/ing' key 'hsts': ",
		},

		ingtypes.BackHSTSMaxAge + " valid": {
			key:      ingtypes.BackHSTSMaxAge,
			value:    "15768000",
			expValue: "15768000",
			expOK:    true,
		},
		ingtypes.BackHSTSMaxAge + " with leading zeros is normalized": {
			key:      ingtypes.BackHSTSMaxAge,
			value:    "007",
			expValue: "7",
			expOK:    true,
		},
		ingtypes.BackHSTSMaxAge + " zero removes the HSTS policy": {
			key:      ingtypes.BackHSTSMaxAge,
			value:    "0",
			expValue: "0",
			expOK:    true,
		},
		ingtypes.BackHSTSMaxAge + " negative": {
			key:        ingtypes.BackHSTSMaxAge,
			value:      "-1",
			expLogging: "WARN ignoring invalid int expression on ingress 'default/ing' key 'hsts-max-age': -1",
		},
		ingtypes.BackHSTSMaxAge + " out of range": {
			key:        ingtypes.BackHSTSMaxAge,
			value:      "99999999999999999999",
			expLogging: "WARN ignoring invalid int expression on ingress 'default/ing' key 'hsts-max-age': 99999999999999999999",
		},
		ingtypes.BackHSTSMaxAge + " not a number": {
			key:        ingtypes.BackHSTSMaxAge,
			value:      "abc",
			expLogging: "WARN ignoring invalid int expression on ingress 'default/ing' key 'hsts-max-age': abc",
		},
		ingtypes.BackHSTSMaxAge + " decimal": {
			key:        ingtypes.BackHSTSMaxAge,
			value:      "1.5",
			expLogging: "WARN ignoring invalid int expression on ingress 'default/ing' key 'hsts-max-age': 1.5",
		},

		ingtypes.BackCorsAllowHeaders + " list": {
			key:      ingtypes.BackCorsAllowHeaders,
			value:    "DNT,X-CustomHeader,Keep-Alive,User-Agent",
			expValue: "DNT,X-CustomHeader,Keep-Alive,User-Agent",
			expOK:    true,
		},
		ingtypes.BackCorsAllowHeaders + " list with spaces": {
			key:      ingtypes.BackCorsAllowHeaders,
			value:    "X-Foo, X-Bar",
			expValue: "X-Foo, X-Bar",
			expOK:    true,
		},
		ingtypes.BackCorsAllowHeaders + " wildcard": {
			key:      ingtypes.BackCorsAllowHeaders,
			value:    "*",
			expValue: "*",
			expOK:    true,
		},
		ingtypes.BackCorsAllowHeaders + " space before comma": {
			key:      ingtypes.BackCorsAllowHeaders,
			value:    "Content-Type , Authorization",
			expValue: "Content-Type , Authorization",
			expOK:    true,
		},
		ingtypes.BackCorsAllowHeaders + " two spaces after comma": {
			key:      ingtypes.BackCorsAllowHeaders,
			value:    "Content-Type,  Authorization",
			expValue: "Content-Type,  Authorization",
			expOK:    true,
		},
		ingtypes.BackCorsAllowHeaders + " tab after comma": {
			key:      ingtypes.BackCorsAllowHeaders,
			value:    "Content-Type,\tAuthorization",
			expValue: "Content-Type,\tAuthorization",
			expOK:    true,
		},
		ingtypes.BackCorsAllowHeaders + " leading space": {
			key:      ingtypes.BackCorsAllowHeaders,
			value:    " Content-Type",
			expValue: " Content-Type",
			expOK:    true,
		},
		ingtypes.BackCorsAllowHeaders + " empty item": {
			key:      ingtypes.BackCorsAllowHeaders,
			value:    "Content-Type,,Authorization",
			expValue: "Content-Type,,Authorization",
			expOK:    true,
		},
		ingtypes.BackCorsAllowHeaders + " trailing comma": {
			key:      ingtypes.BackCorsAllowHeaders,
			value:    "Content-Type,Authorization,",
			expValue: "Content-Type,Authorization,",
			expOK:    true,
		},
		ingtypes.BackCorsAllowHeaders + " all token chars": {
			key:      ingtypes.BackCorsAllowHeaders,
			value:    "a!b#c$d%e&f'g*h+i.j^k_l`m|n~o-p",
			expValue: "a!b#c$d%e&f'g*h+i.j^k_l`m|n~o-p",
			expOK:    true,
		},
		ingtypes.BackCorsAllowHeaders + " wildcard in a list": {
			key:      ingtypes.BackCorsAllowHeaders,
			value:    "Authorization, *",
			expValue: "Authorization, *",
			expOK:    true,
		},
		ingtypes.BackCorsAllowHeaders + " invalid first char": {
			key:        ingtypes.BackCorsAllowHeaders,
			value:      "@foo",
			expLogging: "WARN ignoring invalid cors headers on ingress 'default/ing': @foo",
		},
		ingtypes.BackCorsAllowHeaders + " empty": {
			key:        ingtypes.BackCorsAllowHeaders,
			value:      "",
			expLogging: "WARN ignoring invalid cors headers on ingress 'default/ing': ",
		},
		ingtypes.BackCorsAllowHeaders + " invalid char after a valid header": {
			key:        ingtypes.BackCorsAllowHeaders,
			value:      "X-Foo@",
			expLogging: "WARN ignoring invalid cors headers on ingress 'default/ing': X-Foo@",
		},
		ingtypes.BackCorsAllowHeaders + " space separated": {
			key:        ingtypes.BackCorsAllowHeaders,
			value:      "Content-Type Authorization",
			expLogging: "WARN ignoring invalid cors headers on ingress 'default/ing': Content-Type Authorization",
		},
		ingtypes.BackCorsAllowHeaders + " double quote": {
			key:        ingtypes.BackCorsAllowHeaders,
			value:      `X-Foo" if TRUE #`,
			expLogging: `WARN ignoring invalid cors headers on ingress 'default/ing': X-Foo" if TRUE #`,
		},
		ingtypes.BackCorsAllowHeaders + " percent and dollar": {
			key:      ingtypes.BackCorsAllowHeaders,
			value:    "X$Bacon,X%Value,X'Probs",
			expValue: "X$Bacon,X%Value,X'Probs",
			expOK:    true,
		},
		ingtypes.BackCorsAllowHeaders + " log-format expression": {
			key:        ingtypes.BackCorsAllowHeaders,
			value:      "x%[env(HOSTNAME)]",
			expLogging: "WARN ignoring invalid cors headers on ingress 'default/ing': x%[env(HOSTNAME)]",
		},

		ingtypes.BackCorsAllowMethods + " list": {
			key:      ingtypes.BackCorsAllowMethods,
			value:    "GET, PUT, POST, DELETE, PATCH, OPTIONS",
			expValue: "GET, PUT, POST, DELETE, PATCH, OPTIONS",
			expOK:    true,
		},
		ingtypes.BackCorsAllowMethods + " list without spaces": {
			key:      ingtypes.BackCorsAllowMethods,
			value:    "GET,POST",
			expValue: "GET,POST",
			expOK:    true,
		},
		ingtypes.BackCorsAllowMethods + " wildcard": {
			key:      ingtypes.BackCorsAllowMethods,
			value:    "*",
			expValue: "*",
			expOK:    true,
		},
		ingtypes.BackCorsAllowMethods + " wildcard in a list": {
			key:        ingtypes.BackCorsAllowMethods,
			value:      "GET,*",
			expLogging: "WARN ignoring invalid cors methods on ingress 'default/ing': GET,*",
		},
		ingtypes.BackCorsAllowMethods + " more than one wildcard": {
			key:        ingtypes.BackCorsAllowMethods,
			value:      "**",
			expLogging: "WARN ignoring invalid cors methods on ingress 'default/ing': **",
		},
		ingtypes.BackCorsAllowMethods + " invalid separator": {
			key:        ingtypes.BackCorsAllowMethods,
			value:      "GET;POST",
			expLogging: "WARN ignoring invalid cors methods on ingress 'default/ing': GET;POST",
		},
		ingtypes.BackCorsAllowMethods + " empty": {
			key:        ingtypes.BackCorsAllowMethods,
			value:      "",
			expLogging: "WARN ignoring invalid cors methods on ingress 'default/ing': ",
		},

		ingtypes.BackCorsAllowOrigin + " single": {
			key:      ingtypes.BackCorsAllowOrigin,
			value:    "https://app.example",
			expValue: "https://app.example",
			expOK:    true,
		},
		ingtypes.BackCorsAllowOrigin + " list with port": {
			key:      ingtypes.BackCorsAllowOrigin,
			value:    "https://app.example,http://localhost:8080",
			expValue: "https://app.example,http://localhost:8080",
			expOK:    true,
		},
		ingtypes.BackCorsAllowOrigin + " custom scheme": {
			key:      ingtypes.BackCorsAllowOrigin,
			value:    "capacitor://localhost",
			expValue: "capacitor://localhost",
			expOK:    true,
		},
		ingtypes.BackCorsAllowOrigin + " wildcard": {
			key:      ingtypes.BackCorsAllowOrigin,
			value:    "*",
			expValue: "*",
			expOK:    true,
		},
		ingtypes.BackCorsAllowOrigin + " invalid scheme": {
			key:        ingtypes.BackCorsAllowOrigin,
			value:      "-invalid://app.example",
			expLogging: "WARN ignoring invalid cors origin on ingress 'default/ing': -invalid://app.example",
		},
		ingtypes.BackCorsAllowOrigin + " missing scheme": {
			key:        ingtypes.BackCorsAllowOrigin,
			value:      "app.example",
			expLogging: "WARN ignoring invalid cors origin on ingress 'default/ing': app.example",
		},
		ingtypes.BackCorsAllowOrigin + " with path": {
			key:        ingtypes.BackCorsAllowOrigin,
			value:      "https://app.example/path",
			expLogging: "WARN ignoring invalid cors origin on ingress 'default/ing': https://app.example/path",
		},
		ingtypes.BackCorsAllowOrigin + " space after comma logs the invalid item": {
			key:        ingtypes.BackCorsAllowOrigin,
			value:      "https://app.example, https://other.example",
			expLogging: "WARN ignoring invalid cors origin on ingress 'default/ing':  https://other.example",
		},

		ingtypes.BackCorsAllowOriginRegex + " single": {
			key:      ingtypes.BackCorsAllowOriginRegex,
			value:    `^https://.*\.example$`,
			expValue: `^https://.*\.example$`,
			expOK:    true,
		},
		ingtypes.BackCorsAllowOriginRegex + " list with repetition": {
			key:      ingtypes.BackCorsAllowOriginRegex,
			value:    `^https://[a-z]{1,10}\.example$ ^http://localhost:[0-9]+$`,
			expValue: `^https://[a-z]{1,10}\.example$ ^http://localhost:[0-9]+$`,
			expOK:    true,
		},
		ingtypes.BackCorsAllowOriginRegex + " invalid": {
			key:        ingtypes.BackCorsAllowOriginRegex,
			value:      `^https://valid\.example$ (unclosed`,
			expLogging: "WARN ignoring invalid cors origin regex on ingress 'default/ing': (unclosed",
		},

		ingtypes.BackCorsExposeHeaders + " list": {
			key:      ingtypes.BackCorsExposeHeaders,
			value:    "X-Request-Id,X-Trace-Id",
			expValue: "X-Request-Id,X-Trace-Id",
			expOK:    true,
		},
		ingtypes.BackCorsExposeHeaders + " wildcard": {
			key:      ingtypes.BackCorsExposeHeaders,
			value:    "*",
			expValue: "*",
			expOK:    true,
		},
		ingtypes.BackCorsExposeHeaders + " space before comma": {
			key:      ingtypes.BackCorsExposeHeaders,
			value:    "X-Request-Id , X-Trace-Id",
			expValue: "X-Request-Id , X-Trace-Id",
			expOK:    true,
		},
		ingtypes.BackCorsExposeHeaders + " invalid first char": {
			key:        ingtypes.BackCorsExposeHeaders,
			value:      "@foo",
			expLogging: "WARN ignoring invalid cors expose headers on ingress 'default/ing': @foo",
		},
		ingtypes.BackCorsExposeHeaders + " double quote": {
			key:        ingtypes.BackCorsExposeHeaders,
			value:      `X-Foo" if TRUE #`,
			expLogging: `WARN ignoring invalid cors expose headers on ingress 'default/ing': X-Foo" if TRUE #`,
		},
		ingtypes.BackCorsExposeHeaders + " percent and dollar": {
			key:      ingtypes.BackCorsExposeHeaders,
			value:    "X$Bacon,X%Value,X'Probs",
			expValue: "X$Bacon,X%Value,X'Probs",
			expOK:    true,
		},
		ingtypes.BackCorsExposeHeaders + " log-format expression": {
			key:        ingtypes.BackCorsExposeHeaders,
			value:      "x%[env(HOSTNAME)]",
			expLogging: "WARN ignoring invalid cors expose headers on ingress 'default/ing': x%[env(HOSTNAME)]",
		},
	}
	source := &Source{
		Namespace: "default",
		Name:      "ing",
		Type:      "ingress",
	}
	tested := map[uintptr]bool{}
	for name, test := range testCases {
		validator, found := validators[test.key]
		require.True(t, found, "no validator for key %s", test.key)
		tested[reflect.ValueOf(validator).Pointer()] = true
		t.Run(name, func(t *testing.T) {
			logger := types_helper.NewLoggerMock(t)
			value, ok := validator(validate{
				logger: logger,
				source: source,
				key:    test.key,
				value:  test.value,
			})
			assert.Equal(t, test.expOK, ok)
			assert.Equal(t, test.expValue, value)
			logger.CompareLogging(test.expLogging)
		})
	}
	for key, validator := range validators {
		assert.True(t, tested[reflect.ValueOf(validator).Pointer()], "no test case for the validator of key %s", key)
	}
}
