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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"github.com/go-logr/logr"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/n42-gateway/n42-gateway/pkg/controller/services"
)

type configChecker interface {
	Watched(ctx context.Context, candidate *services.Candidate) (services.WatchResult, error)
	Check(ctx context.Context, candidate *services.Candidate, onlyIfUsed bool) (*services.CheckResult, error)
}

type Handler struct {
	Checker         configChecker
	Timeout         time.Duration // --webhook-timeout
	FailurePolicy   string        // --webhook-failure-policy
	GlobalConfigMap string        // --configmap, "namespace/name" or empty
	ConfigDir       string        // the rendered config dir, the only place that the deny message reads
	Log             logr.Logger
	// every check renders into the same directory
	mu sync.Mutex
}

type outcome struct {
	resp   admission.Response
	result string
	err    error
}

func (h *Handler) Handle(ctx context.Context, req admission.Request) admission.Response {
	start := time.Now()
	candidate := &services.Candidate{
		GroupKind: schema.GroupKind{Group: req.Kind.Group, Kind: req.Kind.Kind},
		Namespace: req.Namespace,
		Name:      objectName(req),
		Object:    req.Object.Raw,
		OldObject: req.OldObject.Raw,
	}
	log := h.Log.WithValues("kind", req.Kind.Kind, "namespace", req.Namespace, "name", candidate.Name, "operation", req.Operation)
	// stop before the API server gives up, so the answer follows --webhook-failure-policy and the error is logged
	ctx, cancel := context.WithTimeout(ctx, h.budget())
	defer cancel()
	o := h.wait(ctx, log, candidate)
	switch {
	case o.err == nil:
	// a check that the context stops fails with a plain error, e.g. "signal: killed", so the context says why
	case errors.Is(ctx.Err(), context.Canceled):
		log.Error(ctx.Err(), "configuration check cancelled by the caller", "elapsed", time.Since(start).String())
		o = outcome{
			resp:   h.onFailure(fmt.Sprintf("N42 Gateway could not check %s. Try again later, or contact your N42 Gateway admin.", candidate)),
			result: "cancelled",
		}
	case ctx.Err() != nil:
		log.Error(ctx.Err(), "configuration check ran out of time", "elapsed", time.Since(start).String(), "timeout", h.Timeout.String())
		o = outcome{
			resp:   h.onFailure(fmt.Sprintf("N42 Gateway could not check %s in time (timeout %s). Try again later, or contact your N42 Gateway admin.", candidate, h.Timeout)),
			result: "timeout",
		}
	default:
		log.Error(o.err, "error checking the configuration")
		// security: the error can name internal paths or objects of other namespaces, so only the log has it
		o = outcome{
			resp:   h.onFailure(fmt.Sprintf("N42 Gateway could not check %s. Try again later, or contact your N42 Gateway admin.", candidate)),
			result: "error",
		}
	}
	log.Info("admission request", "result", o.result, "duration", time.Since(start).String())
	return o.resp
}

func objectName(req admission.Request) string {
	if req.Name != "" {
		return req.Name
	}
	// a delete of a collection and a create with generateName have the name only in the object
	for _, raw := range [][]byte{req.OldObject.Raw, req.Object.Raw} {
		var obj metav1.PartialObjectMetadata
		if json.Unmarshal(raw, &obj) == nil && obj.Name != "" {
			return obj.Name
		}
	}
	return ""
}

// a margin of 1s would leave no time when the timeout is 1s, so a short timeout keeps half of itself
func (h *Handler) budget() time.Duration {
	return h.Timeout - min(time.Second, h.Timeout/2)
}

func (h *Handler) wait(ctx context.Context, log logr.Logger, candidate *services.Candidate) outcome {
	// the buffer lets a check that ends after the deadline finish and free the mutex
	done := make(chan outcome, 1)
	go func() {
		// controller-runtime recovers only in the goroutine of the request, so a panic here would end the process
		defer func() {
			if r := recover(); r != nil {
				err := fmt.Errorf("panic: %v", r)
				// nobody reads the outcome after the deadline, and the stack exists only here
				log.Error(err, "panic checking the configuration", "stack", string(debug.Stack()))
				done <- outcome{err: err}
			}
		}()
		done <- h.validate(ctx, candidate)
	}()
	select {
	case o := <-done:
		return o
	case <-ctx.Done():
		return outcome{err: ctx.Err()}
	}
}

// the warm-up renders into the same directory as the requests, so it waits for its turn here
func (h *Handler) Check(ctx context.Context, candidate *services.Candidate, onlyIfUsed bool) (*services.CheckResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.Checker.Check(ctx, candidate, onlyIfUsed)
}

func (h *Handler) validate(ctx context.Context, candidate *services.Candidate) outcome {
	watch, err := h.Checker.Watched(ctx, candidate)
	if err != nil {
		return outcome{err: err}
	}
	if watch == services.NotWatched {
		return outcome{resp: admission.Allowed(""), result: "not-watched"}
	}
	// Watched only reads, so a request that is not ours never waits behind a check
	h.mu.Lock()
	defer h.mu.Unlock()
	// the deadline can pass while the request waits for its turn
	if ctx.Err() != nil {
		return outcome{err: ctx.Err()}
	}
	res, err := h.Checker.Check(ctx, candidate, watch == services.WatchedIfUsed)
	if err != nil {
		return outcome{err: err}
	}
	if watch == services.WatchedIfUsed && !res.Used {
		return outcome{resp: admission.Allowed(""), result: "not-used"}
	}
	if res.Invalid == nil {
		return outcome{resp: admission.Allowed(""), result: "valid"}
	}
	var global string
	if h.GlobalConfigMap != "" {
		global = "ConfigMap " + h.GlobalConfigMap
	}
	msg := denyMessage(messageInput{
		Subject:      candidate.String(),
		Output:       res.Invalid.Output,
		ConfigDir:    h.ConfigDir,
		ReadFile:     readRegularFile,
		Sources:      res.Sources,
		GlobalSource: global,
	})
	return outcome{resp: admission.Denied(msg), result: "denied"}
}

// far above a real haproxy.cfg, which grows with every backend, so it only stops a file made to fill the memory
const maxConfigSize = 64 << 20

func readRegularFile(name string) ([]byte, error) {
	// security: a link here could point at the webhook's token or TLS key, and a FIFO would block the open
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// security: the sandbox can replace the file after a check of the name, but not the file that is open
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	return io.ReadAll(io.LimitReader(f, maxConfigSize))
}

func (h *Handler) onFailure(message string) admission.Response {
	// security: with Fail the admin chose to block unchecked changes, so a slow or broken check must not let them in
	if h.FailurePolicy == "Fail" {
		return admission.Denied(message)
	}
	return admission.Allowed("")
}
