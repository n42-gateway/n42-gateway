/*
Copyright 2026 The HAProxy Ingress Controller Authors.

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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseIP(t *testing.T) {
	type ipClass int
	const (
		ipv4 ipClass = iota
		ipv6
		ipNone
	)
	testCases := map[string]struct {
		addr     string
		expClass ipClass
	}{
		"ipv4-loopback": {
			addr:     "127.0.0.1",
			expClass: ipv4,
		},
		"ipv4-loopback-prefix": {
			addr:     "127.0.0.1/8",
			expClass: ipv4,
		},
		"ipv4-public": {
			addr:     "200.0.0.10",
			expClass: ipv4,
		},
		"ipv4-public-prefix": {
			addr:     "200.0.0.10/24",
			expClass: ipv4,
		},
		"ipv4-private": {
			addr:     "10.0.0.10",
			expClass: ipv4,
		},
		"ipv4-private-prefix": {
			addr:     "10.0.0.10/24",
			expClass: ipv4,
		},
		"ipv4-in-ipv6": {
			addr:     "::ffff:fa00:fa01",
			expClass: ipv6,
		},
		"ipv4-in-ipv6-prefix": {
			addr:     "::ffff:fa00:fa01/24",
			expClass: ipv6,
		},
		"ipv6-loopback": {
			addr:     "::1",
			expClass: ipv6,
		},
		"ipv6-loopback-prefix": {
			addr:     "::1/128",
			expClass: ipv6,
		},
		"ipv6-public": {
			addr:     "fa00::fa01",
			expClass: ipv6,
		},
		"ipv6-public-prefix": {
			addr:     "fa00::fa01/128",
			expClass: ipv6,
		},
		"hostname-example": {
			addr:     "host.example.com",
			expClass: ipNone,
		},
		"hostname-valid": {
			addr:     "n42-gateway.github.io",
			expClass: ipNone,
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			v4, v6 := parseIP(test.addr)
			assert.Equal(t, test.expClass == ipv4, v4, "is-ipv4")
			assert.Equal(t, test.expClass == ipv6, v6, "is-ipv6")
		})
	}
}

func TestParseReloadConfigMap(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(file, nil, 0644))
	testCases := map[string]struct {
		entry   string
		expName string
		expDir  string
		expErr  bool
	}{
		"name": {
			entry:   "ingress/lists",
			expName: "ingress/lists",
		},
		"name-and-mount-dir": {
			entry:   "ingress/lists=" + dir,
			expName: "ingress/lists",
			expDir:  dir,
		},
		"missing-namespace": {
			entry:  "lists",
			expErr: true,
		},
		"missing-name": {
			entry:  "ingress/",
			expErr: true,
		},
		"missing-namespace-with-mount-dir": {
			entry:  "lists=" + dir,
			expErr: true,
		},
		"empty-mount-dir": {
			entry:  "ingress/lists=",
			expErr: true,
		},
		"relative-mount-dir": {
			entry:  "ingress/lists=.",
			expErr: true,
		},
		"mount-dir-not-found": {
			entry:  "ingress/lists=" + filepath.Join(dir, "missing"),
			expErr: true,
		},
		"mount-dir-is-a-file": {
			entry:  "ingress/lists=" + file,
			expErr: true,
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			name, dir, err := parseReloadConfigMap(test.entry)
			if test.expErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.expName, name)
			assert.Equal(t, test.expDir, dir)
		})
	}
}

func TestParseWatchNamespaces(t *testing.T) {
	testCases := map[string]struct {
		watchNamespaces string
		watchNamespace  string
		expected        []string
	}{
		"all namespaces": {},
		"one namespace": {
			watchNamespaces: "team-a",
			expected:        []string{"team-a"},
		},
		"list": {
			watchNamespaces: "team-a,team-b,team-c",
			expected:        []string{"team-a", "team-b", "team-c"},
		},
		"deprecated flag": {
			watchNamespace: "team-a",
			expected:       []string{"team-a"},
		},
		"both flags, same namespace": {
			watchNamespaces: "team-a",
			watchNamespace:  "team-a",
			expected:        []string{"team-a"},
		},
		"both flags, different namespaces": {
			watchNamespaces: "team-a",
			watchNamespace:  "team-b",
			expected:        []string{"team-a", "team-b"},
		},
		"both flags, namespace already in the list": {
			watchNamespaces: "team-a,team-b",
			watchNamespace:  "team-b",
			expected:        []string{"team-a", "team-b"},
		},
		"spaces around items": {
			watchNamespaces: " team-a , team-b,team-c ",
			watchNamespace:  " team-d ",
			expected:        []string{"team-a", "team-b", "team-c", "team-d"},
		},
		"spaces only and empty items": {
			watchNamespaces: "team-a, ,,team-b",
			watchNamespace:  " ",
			expected:        []string{"team-a", "team-b"},
		},
		"duplicate after trimming": {
			watchNamespaces: "team-a, team-a",
			expected:        []string{"team-a"},
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, test.expected, parseWatchNamespaces(test.watchNamespaces, test.watchNamespace))
		})
	}
}
