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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"

	"github.com/n42-gateway/n42-gateway/pkg/controller/services"
)

type warmChecker struct {
	calls atomic.Int32
}

func (w *warmChecker) Check(context.Context, *services.Candidate, bool) (*services.CheckResult, error) {
	if w.calls.Add(1) < 3 {
		return nil, errors.New("informers not ready")
	}
	return &services.CheckResult{}, nil
}

func TestWarmUpReadyOnlyAfterFirstCheck(t *testing.T) {
	checker := &warmChecker{}
	w := &WarmUp{Checker: checker, Log: logr.Discard(), Interval: 10 * time.Millisecond}
	assert.Error(t, w.Ready(nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = w.Start(ctx) }()
	assert.Eventually(t, func() bool { return w.Ready(nil) == nil }, time.Second, 10*time.Millisecond)
	assert.Equal(t, int32(3), checker.calls.Load())
}

func TestWarmUpWaitsForItsTurn(t *testing.T) {
	// long enough that a warm-up and a request that start together would overlap
	checker := &fakeChecker{watch: services.Watched, result: &services.CheckResult{Used: true}, delay: 100 * time.Millisecond}
	h := newHandler(checker, "Ignore", 5*time.Second, &logSink{})
	w := &WarmUp{Checker: h, Log: logr.Discard(), Interval: 10 * time.Millisecond}
	var wg sync.WaitGroup
	wg.Go(func() { assert.NoError(t, w.Start(context.Background())) })
	wg.Go(func() { assert.True(t, h.Handle(context.Background(), ingressRequest()).Allowed) })
	wg.Wait()
	assert.NoError(t, w.Ready(nil))
	assert.Equal(t, int32(2), checker.checks.Load())
	assert.False(t, checker.overlapped.Load())
}
