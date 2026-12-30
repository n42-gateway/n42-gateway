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

package webhook

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"

	"github.com/n42-gateway/n42-gateway/pkg/controller/services"
)

// the first build starts and syncs the informers, so a pod that is ready answers its first request without that wait
type WarmUp struct {
	Checker interface {
		Check(ctx context.Context, candidate *services.Candidate, onlyIfUsed bool) (*services.CheckResult, error)
	}
	Log      logr.Logger
	Interval time.Duration
	ready    atomic.Bool
}

func (w *WarmUp) Start(ctx context.Context) error {
	ticker := time.NewTicker(w.Interval)
	defer ticker.Stop()
	for {
		res, err := w.Checker.Check(ctx, nil, false)
		if err == nil {
			if res.Invalid != nil {
				w.Log.Error(nil, "the stored configuration is already invalid; every change that the webhook checks is denied until it is fixed", "output", res.Invalid.Output)
			}
			w.ready.Store(true)
			w.Log.Info("webhook warm-up done")
			return nil
		}
		w.Log.Info("webhook warm-up failed, retrying", "error", err.Error())
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (w *WarmUp) Ready(*http.Request) error {
	if !w.ready.Load() {
		return errors.New("webhook warm-up not done")
	}
	return nil
}
