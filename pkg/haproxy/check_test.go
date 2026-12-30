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

package haproxy

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	hatypes "github.com/n42-gateway/n42-gateway/pkg/haproxy/types"
)

func TestCheckConfigWritesAndChecks(t *testing.T) {
	c := setup(t)
	defer c.teardown()
	c.instance.options.IsWebhook = true
	// the webhook renders the configuration of a separate haproxy container too
	c.instance.options.IsExternal = true
	b := c.config.Backends().AcquireBackend("d1", "app", "8080")
	c.httpFrontend(80).AcquireHost("app.local").AddPath(b, "/", hatypes.MatchBegin)

	var gotDir string
	err := c.instance.CheckConfig(context.Background(), func(_ context.Context, cfgDir string) error {
		gotDir = cfgDir
		return nil
	})

	require.NoError(t, err)
	assert.Equal(t, c.tempdir, gotDir)
	assert.Contains(t, c.readConfig(filepath.Join(c.tempdir, "haproxy.cfg")), "backend d1_app_8080")
}

func TestCheckConfigOnlyInWebhookMode(t *testing.T) {
	c := setup(t)
	defer c.teardown()
	c.config.Backends().AcquireBackend("d1", "app", "8080")

	called := false
	err := c.instance.CheckConfig(context.Background(), func(context.Context, string) error {
		called = true
		return nil
	})

	assert.EqualError(t, err, "the configuration check runs only in webhook mode")
	assert.False(t, called)
	assert.NoFileExists(t, filepath.Join(c.tempdir, "haproxy.cfg"))
}

func TestCheckConfigReturnsCheckError(t *testing.T) {
	c := setup(t)
	defer c.teardown()
	c.instance.options.IsWebhook = true

	err := c.instance.CheckConfig(context.Background(), func(context.Context, string) error {
		return &ConfigCheckError{Output: "[ALERT] bad"}
	})

	var checkErr *ConfigCheckError
	require.ErrorAs(t, err, &checkErr)
	assert.Equal(t, "[ALERT] bad", checkErr.Output)
}

func TestCheckConfigRewritesUnchangedShards(t *testing.T) {
	noop := func(context.Context, string) error { return nil }
	allShards := `
INFO-V(2) updated main cfg and 3 backend file(s): [000 001 002]`
	c1 := setupOptions(testOptions{t: t, shardCount: 3})
	defer c1.teardown()
	c1.instance.options.IsWebhook = true
	readShards := func() string {
		files, err := filepath.Glob(filepath.Join(c1.tempdir, "haproxy5-backend*.cfg"))
		require.NoError(t, err)
		var shards strings.Builder
		for _, file := range files {
			shards.WriteString(c1.readConfig(file))
		}
		return shards.String()
	}

	b := c1.config.Backends().AcquireBackend("d1", "app", "8080")
	b.CustomConfigLate = []string{"bogus-keyword 1"}
	c1.httpFrontend(80).AcquireHost("app.local").AddPath(b, "/", hatypes.MatchBegin)
	require.NoError(t, c1.instance.CheckConfig(context.Background(), noop))
	require.Contains(t, readShards(), "bogus-keyword 1")
	c1.logger.CompareLogging(allShards)

	// the webhook builds a new instance and model for every request, on the same directory
	c2 := setupOptions(testOptions{t: t, shardCount: 3})
	defer c2.teardown()
	c2.instance.options.IsWebhook = true
	c2.instance.options.HAProxyCfgDir = c1.tempdir
	require.NoError(t, c2.instance.CheckConfig(context.Background(), noop))
	c2.logger.CompareLogging(allShards)

	assert.NotContains(t, readShards(), "bogus-keyword 1")
}

func TestRunHAProxyCheck(t *testing.T) {
	if _, err := exec.LookPath("haproxy"); err != nil {
		t.Skip("haproxy binary not found")
	}
	dir := t.TempDir()
	cfg := filepath.Join(dir, "haproxy.cfg")

	// haproxy -c fails with "no listener" when the configuration has no bind
	valid := "defaults\n    timeout client 1s\nfrontend f\n    bind 127.0.0.1:8080\n"
	require.NoError(t, os.WriteFile(cfg, []byte(valid), 0600))
	assert.NoError(t, RunHAProxyCheck(context.Background(), dir))

	require.NoError(t, os.WriteFile(cfg, []byte("defaults\n    bogus-keyword 1\n"), 0600))
	err := RunHAProxyCheck(context.Background(), dir)
	var checkErr *ConfigCheckError
	require.True(t, errors.As(err, &checkErr), "expected ConfigCheckError, got %v", err)
	assert.Contains(t, checkErr.Output, "bogus-keyword")
}

func TestRunHAProxyCheckCannotRun(t *testing.T) {
	testCases := map[string]struct {
		script  string
		timeout time.Duration
	}{
		"binary missing": {},
		"killed by a signal": {
			script: "#!/bin/sh\nkill -9 $$\n",
		},
		"context cancelled": {
			// exec: a child left behind would keep the output pipe open after the kill
			script:  "#!/bin/sh\nexec sleep 60\n",
			timeout: 100 * time.Millisecond,
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			bindir := t.TempDir()
			path := bindir
			if test.script != "" {
				require.NoError(t, os.WriteFile(filepath.Join(bindir, "haproxy"), []byte(test.script), 0700))
				path += string(os.PathListSeparator) + os.Getenv("PATH")
			}
			t.Setenv("PATH", path)
			ctx := context.Background()
			if test.timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, test.timeout)
				defer cancel()
			}

			err := RunHAProxyCheck(ctx, t.TempDir())

			var checkErr *ConfigCheckError
			assert.NotErrorAs(t, err, &checkErr)
			assert.ErrorContains(t, err, "error running haproxy -c")
		})
	}
}
