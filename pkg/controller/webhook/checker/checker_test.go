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

package checker

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
	"github.com/n42-gateway/n42-gateway/pkg/haproxy"
)

func socketPath(t *testing.T) string {
	t.Helper()
	// t.TempDir() adds the test name, and a Unix socket path holds only about 100 bytes
	dir, err := os.MkdirTemp("", "ck")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, os.RemoveAll(dir)) })
	socket := filepath.Join(dir, "c.sock")
	require.Less(t, len(socket), 104, "path too long for a Unix socket: %s", socket)
	return socket
}

func start(t *testing.T, socket string, serve func(ctx context.Context) error) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var serveErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		serveErr = serve(ctx)
	}()
	stop = sync.OnceFunc(func() {
		cancel()
		<-done
		assert.NoError(t, serveErr)
	})
	t.Cleanup(stop)
	require.Eventually(t, func() bool {
		select {
		case <-done:
			return true
		default:
		}
		conn, err := net.Dial("unix", socket)
		if err != nil {
			return false
		}
		return conn.Close() == nil
	}, 5*time.Second, 50*time.Millisecond)
	select {
	case <-done:
		// stop reports the error
		t.Fatal("the server stopped at startup")
	default:
	}
	return stop
}

func startServer(t *testing.T, check haproxy.CheckFunc) string {
	t.Helper()
	socket := socketPath(t)
	start(t, socket, func(ctx context.Context) error {
		return Serve(ctx, socket, "/server/dir", check)
	})
	return socket
}

func TestCheckerValid(t *testing.T) {
	var gotDir string
	socket := startServer(t, func(_ context.Context, dir string) error {
		gotDir = dir
		return nil
	})
	assert.NoError(t, NewClient(socket)(context.Background(), "/ignored"))
	assert.Equal(t, "/server/dir", gotDir)
}

func TestCheckerInvalid(t *testing.T) {
	socket := startServer(t, func(context.Context, string) error {
		return &haproxy.ConfigCheckError{Output: "[ALERT] bad"}
	})
	err := NewClient(socket)(context.Background(), "")
	var checkErr *haproxy.ConfigCheckError
	require.ErrorAs(t, err, &checkErr)
	assert.Equal(t, "[ALERT] bad", checkErr.Output)
}

func TestCheckerOtherError(t *testing.T) {
	socket := startServer(t, func(context.Context, string) error {
		return errors.New("haproxy not found")
	})
	err := NewClient(socket)(context.Background(), "")
	var checkErr *haproxy.ConfigCheckError
	assert.False(t, errors.As(err, &checkErr))
	assert.ErrorContains(t, err, "haproxy not found")
}

func TestCheckerNotRunning(t *testing.T) {
	err := NewClient(socketPath(t))(context.Background(), "")
	assert.ErrorIs(t, err, fs.ErrNotExist)
}

func TestCheckerCutAnswer(t *testing.T) {
	socket := socketPath(t)
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, "[ALERT] bad")
		}),
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { assert.NoError(t, server.Close()) })

	err = NewClient(socket)(context.Background(), "")
	var checkErr *haproxy.ConfigCheckError
	assert.False(t, errors.As(err, &checkErr))
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
	assert.ErrorContains(t, err, "error reading the webhook-checker answer")
}

func TestCheckerDeadlineCancelsCheck(t *testing.T) {
	canceled := make(chan struct{})
	socket := startServer(t, func(ctx context.Context, _ string) error {
		select {
		case <-ctx.Done():
			close(canceled)
		case <-time.After(3 * time.Second):
		}
		return ctx.Err()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	begin := time.Now()
	err := NewClient(socket)(ctx, "")
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(begin), time.Second)
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		assert.Fail(t, "the check kept running after its caller left")
	}
}

func TestCheckerDeadlineWhileQueued(t *testing.T) {
	var calls atomic.Int32
	socket := socketPath(t)
	stop := start(t, socket, func(ctx context.Context) error {
		return Serve(ctx, socket, "/server/dir", func(context.Context, string) error {
			calls.Add(1)
			time.Sleep(500 * time.Millisecond)
			return nil
		})
	})
	first := make(chan error, 1)
	go func() { first <- NewClient(socket)(context.Background(), "") }()
	require.Eventually(t, func() bool { return calls.Load() == 1 }, 2*time.Second, 10*time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	begin := time.Now()
	err := NewClient(socket)(ctx, "")
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(begin), 400*time.Millisecond)
	assert.NoError(t, <-first)

	// Serve returns only after the queued request has left the handler
	stop()
	assert.EqualValues(t, 1, calls.Load(), "a check ran for a caller that left")
}

func TestCheckerOneAtATime(t *testing.T) {
	var running, overlaps atomic.Int32
	socket := startServer(t, func(context.Context, string) error {
		if running.Add(1) > 1 {
			overlaps.Add(1)
		}
		time.Sleep(50 * time.Millisecond)
		running.Add(-1)
		return nil
	})
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			assert.NoError(t, NewClient(socket)(context.Background(), ""))
		})
	}
	wg.Wait()
	assert.Zero(t, overlaps.Load())
}

func TestServeReplacesStaleSocket(t *testing.T) {
	socket := socketPath(t)
	stale, err := net.Listen("unix", socket)
	require.NoError(t, err)
	// a killed checker container leaves its socket file in the pod volume
	stale.(*net.UnixListener).SetUnlinkOnClose(false)
	require.NoError(t, stale.Close())
	require.FileExists(t, socket)

	start(t, socket, func(ctx context.Context) error {
		return Serve(ctx, socket, "/server/dir", func(context.Context, string) error { return nil })
	})
	assert.NoError(t, NewClient(socket)(context.Background(), ""))
}

func TestServeSocketMode(t *testing.T) {
	socket := startServer(t, func(context.Context, string) error { return nil })
	info, err := os.Stat(socket)
	require.NoError(t, err)
	assert.Equal(t, fs.FileMode(0660), info.Mode().Perm())
}

func startBlockedCheck(t *testing.T, check haproxy.CheckFunc) (stop func(), answer <-chan error) {
	t.Helper()
	entered := make(chan struct{})
	socket := socketPath(t)
	stop = start(t, socket, func(ctx context.Context) error {
		return Serve(ctx, socket, "/server/dir", func(ctx context.Context, dir string) error {
			close(entered)
			return check(ctx, dir)
		})
	})
	result := make(chan error, 1)
	go func() { result <- NewClient(socket)(context.Background(), "") }()
	select {
	case <-entered:
	case err := <-result:
		t.Fatalf("the client returned before the check started: %v", err)
	}
	return stop, result
}

func TestServeStopLetsCheckFinish(t *testing.T) {
	stop, answer := startBlockedCheck(t, func(ctx context.Context, _ string) error {
		select {
		case <-ctx.Done():
		case <-time.After(200 * time.Millisecond):
		}
		return ctx.Err()
	})
	stop()
	assert.NoError(t, <-answer)
}

func TestServeStopCancelsSlowCheck(t *testing.T) {
	canceled := make(chan struct{})
	stop, answer := startBlockedCheck(t, func(ctx context.Context, _ string) error {
		select {
		case <-ctx.Done():
			close(canceled)
		case <-time.After(shutdownTimeout + 3*time.Second):
		}
		return ctx.Err()
	})
	begin := time.Now()
	stop()
	assert.GreaterOrEqual(t, time.Since(begin), shutdownTimeout)
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		assert.Fail(t, "the check kept running after Serve returned")
	}
	assert.Error(t, <-answer)
}

func TestRunChecksPrefixedDir(t *testing.T) {
	bindir := t.TempDir()
	argsFile := filepath.Join(bindir, "args")
	script := "#!/bin/sh\necho \"$@\" > " + argsFile + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(bindir, "haproxy"), []byte(script), 0700))
	t.Setenv("PATH", bindir+string(os.PathListSeparator)+os.Getenv("PATH"))

	socket := socketPath(t)
	start(t, socket, func(ctx context.Context) error {
		return Run(ctx, &config.Options{Mode: config.ModeWebhookChecker, WebhookCheckerSocket: socket, LocalFSPrefix: "/prefix"})
	})
	require.NoError(t, NewClient(socket)(context.Background(), ""))

	args, err := os.ReadFile(argsFile)
	require.NoError(t, err)
	assert.Equal(t, "-c -f /prefix/etc/haproxy\n", string(args))
}

func TestRunOnlyInWebhookCheckerMode(t *testing.T) {
	for _, mode := range []string{config.ModeController, config.ModeWebhook} {
		t.Run(mode, func(t *testing.T) {
			socket := socketPath(t)

			err := Run(context.Background(), &config.Options{Mode: mode, WebhookCheckerSocket: socket})

			assert.EqualError(t, err, "the webhook-checker runs only with --mode=webhook-checker")
			assert.NoFileExists(t, socket)
		})
	}
}
