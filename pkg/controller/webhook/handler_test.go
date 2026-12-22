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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	admissionv1 "k8s.io/api/admission/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/n42-gateway/n42-gateway/pkg/controller/services"
	"github.com/n42-gateway/n42-gateway/pkg/haproxy"
)

type fakeChecker struct {
	watch      services.WatchResult
	notWatched string // the name of a candidate that is not watched
	watchErr   error
	result     *services.CheckResult
	checkErr   error
	panicMsg   string
	delay      time.Duration
	// a check that timed out still runs when the test reads what the fake recorded
	checks     atomic.Int32
	watched    atomic.Pointer[services.Candidate]
	checked    atomic.Pointer[services.Candidate]
	onlyIfUsed atomic.Bool
	running    atomic.Int32
	overlapped atomic.Bool
}

func (f *fakeChecker) Watched(_ context.Context, candidate *services.Candidate) (services.WatchResult, error) {
	f.watched.Store(candidate)
	if candidate.Name == f.notWatched {
		return services.NotWatched, nil
	}
	return f.watch, f.watchErr
}

func (f *fakeChecker) Check(_ context.Context, candidate *services.Candidate, onlyIfUsed bool) (*services.CheckResult, error) {
	if f.running.Add(1) > 1 {
		f.overlapped.Store(true)
	}
	defer f.running.Add(-1)
	f.checks.Add(1)
	f.checked.Store(candidate)
	f.onlyIfUsed.Store(onlyIfUsed)
	time.Sleep(f.delay)
	if f.panicMsg != "" {
		panic(f.panicMsg)
	}
	return f.result, f.checkErr
}

type logSink struct {
	mu    sync.Mutex
	lines []string
}

func (l *logSink) logger() logr.Logger {
	return funcr.New(func(_, args string) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.lines = append(l.lines, args)
	}, funcr.Options{})
}

func (l *logSink) matching(s string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var lines []string
	for _, line := range l.lines {
		if strings.Contains(line, s) {
			lines = append(lines, line)
		}
	}
	return lines
}

func (l *logSink) contains(s string) bool {
	return len(l.matching(s)) > 0
}

const (
	requestLog = `"msg"="admission request"`
	timeoutLog = `"msg"="configuration check ran out of time" "error"="context deadline exceeded"`
	panicLog   = `"msg"="panic checking the configuration" "error"="panic: boom"`
)

func ingressRequest() admission.Request {
	return admission.Request{AdmissionRequest: admissionv1.AdmissionRequest{
		Kind:      metav1.GroupVersionKind{Group: "networking.k8s.io", Version: "v1", Kind: "Ingress"},
		Namespace: "default",
		Name:      "app",
		Operation: admissionv1.Create,
		Object:    runtime.RawExtension{Raw: []byte(`{"metadata":{"name":"app"}}`)},
	}}
}

func newHandler(c *fakeChecker, policy string, timeout time.Duration, sink *logSink) *Handler {
	return &Handler{Checker: c, Timeout: timeout, FailurePolicy: policy, Log: sink.logger()}
}

func TestHandler(t *testing.T) {
	invalid := &services.CheckResult{Used: true, Invalid: &haproxy.ConfigCheckError{Output: "[ALERT]    (1) : config : something bad\n"}}
	// longer than the 550ms that a timeout of 1.1s leaves for the check
	slow := 800 * time.Millisecond
	testCases := map[string]struct {
		checker       *fakeChecker
		policy        string
		expAllowed    bool
		expMessage    string
		expChecks     int32
		expOnlyIfUsed bool
		expLog        string
		expResult     string
	}{
		"not watched": {
			checker:    &fakeChecker{watch: services.NotWatched},
			expAllowed: true,
			expResult:  "not-watched",
		},
		"watched if used, not used": {
			checker:       &fakeChecker{watch: services.WatchedIfUsed, result: &services.CheckResult{}},
			expAllowed:    true,
			expChecks:     1,
			expOnlyIfUsed: true,
			expResult:     "not-used",
		},
		"watched if used, used": {
			checker:       &fakeChecker{watch: services.WatchedIfUsed, result: invalid},
			expMessage:    "N42 Gateway rejected Ingress default/app: the HAProxy configuration would be invalid.",
			expChecks:     1,
			expOnlyIfUsed: true,
			expResult:     "denied",
		},
		"valid": {
			checker:    &fakeChecker{watch: services.Watched, result: &services.CheckResult{Used: true}},
			expAllowed: true,
			expChecks:  1,
			expResult:  "valid",
		},
		"invalid": {
			checker:    &fakeChecker{watch: services.Watched, result: invalid},
			expMessage: "N42 Gateway rejected Ingress default/app: the HAProxy configuration would be invalid.",
			expChecks:  1,
			expResult:  "denied",
		},
		"error with Ignore": {
			checker:    &fakeChecker{watch: services.Watched, checkErr: errors.New("boom")},
			policy:     "Ignore",
			expAllowed: true,
			expChecks:  1,
			expLog:     `"msg"="error checking the configuration" "error"="boom"`,
			expResult:  "error",
		},
		"error with Fail": {
			checker:    &fakeChecker{watch: services.Watched, checkErr: errors.New("boom")},
			policy:     "Fail",
			expMessage: "N42 Gateway could not check Ingress default/app. Try again later, or contact your N42 Gateway admin.",
			expChecks:  1,
			expLog:     `"msg"="error checking the configuration" "error"="boom"`,
			expResult:  "error",
		},
		"watch error with Fail": {
			checker:    &fakeChecker{watchErr: errors.New("boom")},
			policy:     "Fail",
			expMessage: "N42 Gateway could not check Ingress default/app. Try again later, or contact your N42 Gateway admin.",
			expLog:     `"msg"="error checking the configuration" "error"="boom"`,
			expResult:  "error",
		},
		"panic with Ignore": {
			checker:    &fakeChecker{watch: services.Watched, panicMsg: "boom"},
			policy:     "Ignore",
			expAllowed: true,
			expChecks:  1,
			expLog:     `"msg"="error checking the configuration" "error"="panic: boom"`,
			expResult:  "error",
		},
		"panic with Fail": {
			checker:    &fakeChecker{watch: services.Watched, panicMsg: "boom"},
			policy:     "Fail",
			expMessage: "N42 Gateway could not check Ingress default/app. Try again later, or contact your N42 Gateway admin.",
			expChecks:  1,
			expLog:     `"msg"="error checking the configuration" "error"="panic: boom"`,
			expResult:  "error",
		},
		"timeout with Ignore": {
			checker:    &fakeChecker{watch: services.Watched, result: &services.CheckResult{Used: true}, delay: slow},
			policy:     "Ignore",
			expAllowed: true,
			expChecks:  1,
			expLog:     timeoutLog,
			expResult:  "timeout",
		},
		"timeout with Fail": {
			checker:    &fakeChecker{watch: services.Watched, result: &services.CheckResult{Used: true}, delay: slow},
			policy:     "Fail",
			expMessage: "N42 Gateway could not check Ingress default/app in time (timeout 1.1s). Try again later, or contact your N42 Gateway admin.",
			expChecks:  1,
			expLog:     timeoutLog,
			expResult:  "timeout",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			policy := test.policy
			if policy == "" {
				policy = "Ignore"
			}
			sink := &logSink{}
			h := newHandler(test.checker, policy, 1100*time.Millisecond, sink)
			resp := h.Handle(context.Background(), ingressRequest())
			assert.Equal(t, test.expAllowed, resp.Allowed)
			if test.expMessage != "" {
				assert.Contains(t, resp.Result.Message, test.expMessage)
			}
			assert.Equal(t, test.expChecks, test.checker.checks.Load())
			assert.Equal(t, test.expOnlyIfUsed, test.checker.onlyIfUsed.Load())
			if test.expLog != "" {
				assert.True(t, sink.contains(test.expLog), "log has no %q: %v", test.expLog, sink.lines)
			}
			if requests := sink.matching(requestLog); assert.Len(t, requests, 1) {
				assert.Contains(t, requests[0], fmt.Sprintf(`"result"=%q`, test.expResult))
			}
		})
	}
}

func TestHandlerCandidate(t *testing.T) {
	object := []byte(`{"metadata":{"name":"app"}}`)
	oldObject := []byte(`{"metadata":{"name":"app","labels":{"old":"true"}}}`)
	ingress := metav1.GroupVersionKind{Group: "networking.k8s.io", Version: "v1", Kind: "Ingress"}
	gkIngress := schema.GroupKind{Group: "networking.k8s.io", Kind: "Ingress"}
	testCases := map[string]struct {
		req admissionv1.AdmissionRequest
		exp services.Candidate
	}{
		"create": {
			req: admissionv1.AdmissionRequest{Kind: ingress, Namespace: "default", Name: "app", Operation: admissionv1.Create,
				Object: runtime.RawExtension{Raw: object}},
			exp: services.Candidate{GroupKind: gkIngress, Namespace: "default", Name: "app", Object: object},
		},
		"update": {
			req: admissionv1.AdmissionRequest{Kind: ingress, Namespace: "default", Name: "app", Operation: admissionv1.Update,
				Object: runtime.RawExtension{Raw: object}, OldObject: runtime.RawExtension{Raw: oldObject}},
			exp: services.Candidate{GroupKind: gkIngress, Namespace: "default", Name: "app", Object: object, OldObject: oldObject},
		},
		"delete": {
			req: admissionv1.AdmissionRequest{Kind: ingress, Namespace: "default", Name: "app", Operation: admissionv1.Delete,
				OldObject: runtime.RawExtension{Raw: oldObject}},
			exp: services.Candidate{GroupKind: gkIngress, Namespace: "default", Name: "app", OldObject: oldObject},
		},
		"collection delete": {
			req: admissionv1.AdmissionRequest{Kind: ingress, Namespace: "default", Operation: admissionv1.Delete,
				OldObject: runtime.RawExtension{Raw: oldObject}},
			exp: services.Candidate{GroupKind: gkIngress, Namespace: "default", Name: "app", OldObject: oldObject},
		},
		"create with a generated name": {
			req: admissionv1.AdmissionRequest{Kind: ingress, Namespace: "default", Operation: admissionv1.Create,
				Object: runtime.RawExtension{Raw: object}},
			exp: services.Candidate{GroupKind: gkIngress, Namespace: "default", Name: "app", Object: object},
		},
		"cluster-scoped kind": {
			req: admissionv1.AdmissionRequest{
				Kind: metav1.GroupVersionKind{Group: "gateway.networking.k8s.io", Version: "v1", Kind: "GatewayClass"},
				Name: "n42", Operation: admissionv1.Create, Object: runtime.RawExtension{Raw: object}},
			exp: services.Candidate{GroupKind: schema.GroupKind{Group: "gateway.networking.k8s.io", Kind: "GatewayClass"}, Name: "n42", Object: object},
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			checker := &fakeChecker{watch: services.Watched, result: &services.CheckResult{Used: true}}
			h := newHandler(checker, "Ignore", 1100*time.Millisecond, &logSink{})
			resp := h.Handle(context.Background(), admission.Request{AdmissionRequest: test.req})
			assert.True(t, resp.Allowed)
			assert.Equal(t, &test.exp, checker.watched.Load())
			assert.Equal(t, &test.exp, checker.checked.Load())
		})
	}
}

func TestHandlerChecksAfterPanic(t *testing.T) {
	checker := &fakeChecker{watch: services.Watched, panicMsg: "boom"}
	sink := &logSink{}
	h := newHandler(checker, "Fail", 1100*time.Millisecond, sink)
	for range 2 {
		resp := h.Handle(context.Background(), ingressRequest())
		assert.Contains(t, resp.Result.Message, "N42 Gateway could not check Ingress default/app.")
	}
	assert.Equal(t, int32(2), checker.checks.Load())
	if panics := sink.matching(panicLog); assert.Len(t, panics, 2) {
		assert.Contains(t, panics[0], `"name"="app"`)
		assert.Contains(t, panics[0], "(*fakeChecker).Check")
	}
}

func TestHandlerLogsPanicAfterDeadline(t *testing.T) {
	checker := &fakeChecker{watch: services.Watched, panicMsg: "boom", delay: 300 * time.Millisecond}
	sink := &logSink{}
	h := newHandler(checker, "Fail", 200*time.Millisecond, sink)
	resp := h.Handle(context.Background(), ingressRequest())
	assert.Contains(t, resp.Result.Message, "in time")
	assert.Empty(t, sink.matching(panicLog))
	assert.Eventually(t, func() bool {
		return sink.contains(panicLog)
	}, 2*time.Second, 10*time.Millisecond)
}

func TestHandlerCancelledCaller(t *testing.T) {
	checker := &fakeChecker{watch: services.Watched, result: &services.CheckResult{Used: true}, delay: 300 * time.Millisecond}
	sink := &logSink{}
	h := newHandler(checker, "Fail", 1100*time.Millisecond, sink)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	resp := h.Handle(ctx, ingressRequest())
	assert.False(t, resp.Allowed)
	assert.Contains(t, resp.Result.Message, "N42 Gateway could not check Ingress default/app.")
	assert.True(t, sink.contains(`"msg"="configuration check cancelled by the caller" "error"="context canceled"`), "log: %v", sink.lines)
	assert.False(t, sink.contains("ran out of time"))
	if requests := sink.matching(requestLog); assert.Len(t, requests, 1) {
		assert.Contains(t, requests[0], `"result"="cancelled"`)
	}
}

func TestHandlerBudget(t *testing.T) {
	testCases := map[string]struct {
		timeout time.Duration
		exp     time.Duration
	}{
		"shortest timeout": {timeout: time.Second, exp: 500 * time.Millisecond},
		"short timeout":    {timeout: 1100 * time.Millisecond, exp: 550 * time.Millisecond},
		"twice the margin": {timeout: 2 * time.Second, exp: time.Second},
		"default timeout":  {timeout: 10 * time.Second, exp: 9 * time.Second},
		"longest timeout":  {timeout: 30 * time.Second, exp: 29 * time.Second},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			h := &Handler{Timeout: test.timeout}
			assert.Equal(t, test.exp, h.budget())
		})
	}
}

func TestHandlerSecondRequestTimesOutWhileWaiting(t *testing.T) {
	// the first check fits in the 750ms that a timeout of 1.5s leaves, the wait for it plus a second check does not
	checker := &fakeChecker{watch: services.Watched, result: &services.CheckResult{Used: true}, delay: 500 * time.Millisecond}
	sink := &logSink{}
	h := newHandler(checker, "Fail", 1500*time.Millisecond, sink)
	var wg sync.WaitGroup
	responses := make([]admission.Response, 2)
	for i := range responses {
		wg.Go(func() {
			responses[i] = h.Handle(context.Background(), ingressRequest())
		})
		time.Sleep(50 * time.Millisecond)
	}
	wg.Wait()
	assert.True(t, responses[0].Allowed)
	assert.False(t, responses[1].Allowed)
	assert.Contains(t, responses[1].Result.Message, "in time")
	assert.True(t, sink.contains("configuration check ran out of time"))
}

func TestHandlerAnswersNotWatchedWhileChecking(t *testing.T) {
	checker := &fakeChecker{watch: services.Watched, notWatched: "other", result: &services.CheckResult{Used: true}, delay: 500 * time.Millisecond}
	h := newHandler(checker, "Fail", 10*time.Second, &logSink{})
	var wg sync.WaitGroup
	wg.Go(func() {
		assert.True(t, h.Handle(context.Background(), ingressRequest()).Allowed)
	})
	time.Sleep(50 * time.Millisecond)
	other := ingressRequest()
	other.Name = "other"

	start := time.Now()
	resp := h.Handle(context.Background(), other)

	assert.True(t, resp.Allowed)
	assert.Less(t, time.Since(start), checker.delay/2)
	wg.Wait()
}

func TestHandlerSkipsCheckAfterDeadline(t *testing.T) {
	checker := &fakeChecker{watch: services.Watched, result: &services.CheckResult{Used: true}, delay: 300 * time.Millisecond}
	sink := &logSink{}
	h := newHandler(checker, "Fail", 200*time.Millisecond, sink)
	var wg sync.WaitGroup
	responses := make([]admission.Response, 2)
	for i := range responses {
		wg.Go(func() {
			responses[i] = h.Handle(context.Background(), ingressRequest())
		})
		time.Sleep(50 * time.Millisecond)
	}
	wg.Wait()
	for _, resp := range responses {
		assert.False(t, resp.Allowed)
		assert.Contains(t, resp.Result.Message, "in time")
	}
	assert.Len(t, sink.matching(timeoutLog), 2)
	// the second request gets its turn only when the first check ends
	time.Sleep(checker.delay)
	assert.Equal(t, int32(1), checker.checks.Load())
}

func TestHandlerDenyMessage(t *testing.T) {
	testCases := map[string]struct {
		symlink bool
		fifo    bool
		line    int
		exp     string
		notExp  string
	}{
		"own backend": {
			line: 7,
			exp:  "  backend default_app_8080 (from Ingress default/app):\n    line: bogus-keyword 1\n    error: something bad\n",
		},
		"global section": {
			line: 2,
			exp:  "  global (from ConfigMap ingress/n42-gateway):\n    error: something bad\n",
		},
		"symlink is not read": {
			symlink: true,
			line:    7,
			exp:     "something bad",
			notExp:  "bogus-keyword",
		},
		// a FIFO without a writer blocks a plain open, and the request would run out of time and be allowed
		"fifo is not read": {
			fifo: true,
			line: 7,
			exp:  "something bad",
		},
	}
	for name, test := range testCases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			cfg := filepath.Join(dir, "haproxy.cfg")
			switch {
			case test.symlink:
				target := filepath.Join(t.TempDir(), "haproxy.cfg")
				require.NoError(t, os.WriteFile(target, []byte(testCfg), 0600))
				require.NoError(t, os.Symlink(target, cfg))
			case test.fifo:
				require.NoError(t, syscall.Mkfifo(cfg, 0600))
			default:
				require.NoError(t, os.WriteFile(cfg, []byte(testCfg), 0600))
			}
			output := fmt.Sprintf("[ALERT]    (1) : config : parsing [%s:%d] : something bad\n", cfg, test.line)
			checker := &fakeChecker{watch: services.Watched, result: &services.CheckResult{
				Used:    true,
				Invalid: &haproxy.ConfigCheckError{Output: output},
				Sources: sources,
			}}
			h := newHandler(checker, "Ignore", 1100*time.Millisecond, &logSink{})
			h.ConfigDir = dir
			h.GlobalConfigMap = "ingress/n42-gateway"
			resp := h.Handle(context.Background(), ingressRequest())
			assert.False(t, resp.Allowed)
			assert.Contains(t, resp.Result.Message, test.exp)
			if test.notExp != "" {
				assert.NotContains(t, resp.Result.Message, test.notExp)
			}
		})
	}
}

func TestReadRegularFileStopsAtLimit(t *testing.T) {
	name := filepath.Join(t.TempDir(), "haproxy.cfg")
	require.NoError(t, os.WriteFile(name, nil, 0600))
	// a sparse file, so nothing is written
	require.NoError(t, os.Truncate(name, maxConfigSize+1))
	content, err := readRegularFile(name)
	require.NoError(t, err)
	// assert.Len would print the content
	assert.Equal(t, maxConfigSize, len(content))
}
