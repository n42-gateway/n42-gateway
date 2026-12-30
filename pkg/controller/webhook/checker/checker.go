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

// Package checker checks untrusted configuration in a container without Kubernetes credentials.
package checker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/n42-gateway/n42-gateway/pkg/controller/config"
	"github.com/n42-gateway/n42-gateway/pkg/haproxy"
)

const shutdownTimeout = 5 * time.Second

func Run(ctx context.Context, opt *config.Options) error {
	if opt.Mode != config.ModeWebhookChecker {
		return errors.New("the webhook-checker runs only with --mode=webhook-checker")
	}
	return Serve(ctx, opt.WebhookCheckerSocket, opt.LocalFSPrefix+"/etc/haproxy", haproxy.RunHAProxyCheck)
}

func Serve(ctx context.Context, socketPath, cfgDir string, check haproxy.CheckFunc) error {
	// a container that was killed leaves its socket file in the pod volume
	if err := os.Remove(socketPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return err
	}
	// security: only the pod's user and group can ask for a check
	if err := os.Chmod(socketPath, 0660); err != nil {
		_ = listener.Close()
		return err
	}
	// parallel callers must not multiply the memory that haproxy uses
	var mu sync.Mutex
	mux := http.NewServeMux()
	mux.HandleFunc("POST /check", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		// a caller can give up while it waits for its turn
		err := r.Context().Err()
		if err == nil {
			// security: the request carries no path, so a caller cannot make haproxy read files outside cfgDir
			err = check(r.Context(), cfgDir)
		}
		var invalid *haproxy.ConfigCheckError
		switch {
		case err == nil:
			w.WriteHeader(http.StatusOK)
		case errors.As(err, &invalid):
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, invalid.Output)
		default:
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		// a running check gets a few seconds to answer; a slower one is cut
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		if server.Shutdown(shutdownCtx) != nil {
			_ = server.Close()
		}
	}()
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	// server.Serve returns as soon as Shutdown starts
	<-stopped
	return nil
}

func NewClient(socketPath string) haproxy.CheckFunc {
	httpClient := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", socketPath)
		},
	}}
	// the checker has a fixed directory, so cfgDir is not sent
	return func(ctx context.Context, _ string) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://webhook-checker/check", nil)
		if err != nil {
			return fmt.Errorf("error creating the webhook-checker request: %w", err)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return fmt.Errorf("error calling the webhook-checker: %w", err)
		}
		defer resp.Body.Close()
		// security: the answer comes from the sandbox, so its size is bounded
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return fmt.Errorf("error reading the webhook-checker answer: %w", err)
		}
		switch resp.StatusCode {
		case http.StatusOK:
			return nil
		case http.StatusUnprocessableEntity:
			return &haproxy.ConfigCheckError{Output: string(body)}
		default:
			return fmt.Errorf("webhook-checker returned %d: %s", resp.StatusCode, body)
		}
	}
}
