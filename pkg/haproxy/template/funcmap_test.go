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

package template

import (
	"testing"
)

func TestHALogFormatQuote(t *testing.T) {
	testCases := map[string]struct {
		input    string
		expected string
	}{
		"empty": {
			input:    "",
			expected: `""`,
		},
		"plain value": {
			input:    "Content-Type, Authorization",
			expected: `"Content-Type, Authorization"`,
		},
		"single quote": {
			input:    "X'Probs",
			expected: `"X'Probs"`,
		},
		"dollar": {
			input:    "X$Bacon",
			expected: `"X\$Bacon"`,
		},
		"environment variable": {
			input:    "${HOME}",
			expected: `"\${HOME}"`,
		},
		"percent": {
			input:    "X%Value",
			expected: `"X%%Value"`,
		},
		"log-format expression": {
			input:    "%[env(HOSTNAME)]",
			expected: `"%%[env(HOSTNAME)]"`,
		},
		"double quote": {
			input:    `X-Foo" if TRUE #`,
			expected: `"X-Foo\" if TRUE #"`,
		},
		"backslash": {
			input:    `X\Foo`,
			expected: `"X\\Foo"`,
		},
		"backslash before double quote": {
			input:    `X\" if TRUE #`,
			expected: `"X\\\" if TRUE #"`,
		},
		"backslash before dollar": {
			input:    `X\$HOME`,
			expected: `"X\\\$HOME"`,
		},
		"line feed": {
			input:    "X-Foo\nX-Bar",
			expected: `"X-Foo\\nX-Bar"`,
		},
		"carriage return and line feed": {
			input:    "X-Foo\r\nhttp-request deny",
			expected: `"X-Foo\\r\\nhttp-request deny"`,
		},
		"tab": {
			input:    "Content-Type,\tAuthorization",
			expected: "\"Content-Type,\tAuthorization\"",
		},
		"tab next to line feed": {
			input:    "X-Foo\t\nX-Bar",
			expected: "\"X-Foo\t\\\\nX-Bar\"",
		},
		"null and delete bytes": {
			input:    "X\x00Foo\x7F",
			expected: `"X\\x00Foo\\x7F"`,
		},
		"backslash before line feed": {
			input:    "X\\\nFoo",
			expected: `"X\\\\nFoo"`,
		},
		"list with dollar, percent and single quote": {
			input:    "X$Bacon,X%Value,X'Probs",
			expected: `"X\$Bacon,X%%Value,X'Probs"`,
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			if actual := haLogFormatQuote(test.input); actual != test.expected {
				t.Errorf("haLogFormatQuote(%q): expected %s, got %s", test.input, test.expected, actual)
			}
		})
	}
}
