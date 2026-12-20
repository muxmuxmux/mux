//go:build cgo && analyzer_llama && arm64 && (android || darwin)

package main

/*
#cgo LDFLAGS: -lllama -lggml
#include "analyzer_llama.h"
#include <llama.h>
#include <ggml-backend.h>
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
	"unsafe"

	"most/core/api"
)

// A vetted package can stamp both fields. They are never read from app JSON or a URL.
var analyzerApprovedSHA256, analyzerApprovedSize string
var analyzerLlamaInit sync.Once

var llamaWorkerState struct {
	sync.Mutex
	owner  *api.Core
	worker *analyzerLlamaWorker
}

type analyzerLlamaWorker struct {
	mu     sync.Mutex
	model  *C.struct_llama_model
	host   *api.AnalyzerNativeHost
	id     string
	cancel context.CancelFunc
	work   sync.WaitGroup
}

type llamaRequest struct {
	ID           string `json:"id"`
	Operation    string `json:"operation"`
	Prompt       string `json:"prompt"`
	OutputTokens int    `json:"output_tokens"`
}

func llamaWithCancel[T any](ctx context.Context, run func(*C.struct_mux_analyzer_cancel) T) (T, error) {
	flag := C.mux_analyzer_cancel_new()
	if flag == nil {
		var zero T
		return zero, errors.New("Analyzer cancel allocation failed")
	}
	defer C.mux_analyzer_cancel_free(flag)
	done, joined := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(joined)
		select {
		case <-ctx.Done():
			C.mux_analyzer_cancel_set(flag)
		case <-done:
		}
	}()
	out := run(flag)
	close(done)
	<-joined
	return out, ctx.Err()
}

func prepareAnalyzerLlamaResult(c *api.Core, dataDir string) analyzerPrepareOutcome {
	return prepareAnalyzerLlamaContext(context.Background(), c, dataDir)
}

func prepareAnalyzerLlamaContext(parent context.Context, c *api.Core, dataDir string) analyzerPrepareOutcome {
	descriptor, ok := approvedAnalyzerModel()
	if !ok {
		return analyzerPrepareDisabled
	}
	llamaWorkerState.Lock()
	defer llamaWorkerState.Unlock()
	mu.Lock()
	current := core == c && c != nil
	mu.Unlock()
	if !current || parent.Err() != nil {
		return analyzerPrepareHostClosed
	}
	if llamaWorkerState.owner == c {
		return analyzerPrepared
	}
	if llamaWorkerState.worker != nil {
		return analyzerPrepareLoadFailed
	}
	f, err := openAnalyzerModelContext(parent, dataDir, descriptor.SHA256, descriptor.SizeBytes)
	if err != nil {
		if errors.Is(err, errAnalyzerModelFileUnavailable) {
			return analyzerPrepareFileMissing
		}
		return analyzerPrepareFileInvalid
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	analyzerLlamaInit.Do(func() { C.llama_backend_init() })
	var loadResult C.enum_mux_analyzer_load_result
	model, err := llamaWithCancel(ctx, func(flag *C.struct_mux_analyzer_cancel) *C.struct_llama_model {
		return C.mux_analyzer_load(C.int(f.Fd()), C.bool(descriptor.isAndroidGranite()), flag, &loadResult)
	})
	if err != nil || model == nil {
		if model != nil {
			C.mux_analyzer_unload(model)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return analyzerPrepareLoadTimedOut
		}
		if loadResult == C.MUX_ANALYZER_LOAD_REJECTED {
			return analyzerPrepareModelRejected
		}
		return analyzerPrepareLoadFailed
	}
	worker := &analyzerLlamaWorker{model: model, host: c.NativeAnalyzerHost()}
	var modelID api.AnalyzerNativeModel
	if descriptor.isAndroidGranite() {
		modelID = api.AnalyzerModelGranite33
	}
	if !worker.host.RegisterModel(worker.dispatch, true, modelID) {
		C.mux_analyzer_unload(model)
		return analyzerPrepareHostClosed
	}
	llamaWorkerState.owner, llamaWorkerState.worker = c, worker
	return analyzerPrepared
}

func stopAnalyzerLlama(c *api.Core) {
	llamaWorkerState.Lock()
	defer llamaWorkerState.Unlock()
	if llamaWorkerState.owner != c {
		return
	}
	w := llamaWorkerState.worker
	w.host.SetQuiescing(true)
	defer w.host.SetQuiescing(false)
	w.host.Register(nil, false)
	w.mu.Lock()
	if w.cancel != nil {
		w.cancel()
	}
	w.mu.Unlock()
	w.work.Wait()
	C.mux_analyzer_unload(w.model)
	llamaWorkerState.owner, llamaWorkerState.worker = nil, nil
}

func (w *analyzerLlamaWorker) dispatch(raw []byte) bool {
	var req llamaRequest
	if json.Unmarshal(raw, &req) != nil || req.ID == "" || len(req.Prompt) > api.AnalyzerNativePromptByteLimit {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if req.Operation == "cancel" {
		if w.id == req.ID && w.cancel != nil {
			w.cancel()
		}
		return true
	}
	if _, ok := analyzerOutputShape(req.Operation); w.id != "" || (req.Operation != "count" && !ok) {
		return false
	}
	deadline := 20 * time.Second
	if req.Operation == "generate_chat" {
		deadline = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	w.id, w.cancel = req.ID, cancel
	w.work.Add(1)
	go func() {
		defer w.work.Done()
		defer cancel()
		response := w.execute(ctx, req)
		w.mu.Lock()
		w.id, w.cancel = "", nil
		w.mu.Unlock()
		wire, _ := json.Marshal(response)
		w.host.Complete(wire)
	}()
	return true
}

func analyzerOutputShape(operation string) (C.enum_mux_analyzer_output_shape, bool) {
	switch operation {
	case "generate":
		return C.MUX_ANALYZER_OUTPUT_ARRIVAL, true
	case "generate_tracking":
		return C.MUX_ANALYZER_OUTPUT_ARRIVAL_TRACKING, true
	case "generate_trigger":
		return C.MUX_ANALYZER_OUTPUT_TRIGGER, true
	case "generate_followup_sync":
		return C.MUX_ANALYZER_OUTPUT_FOLLOWUP_SYNC, true
	case "generate_chat":
		return C.MUX_ANALYZER_OUTPUT_CHAT, true
	default:
		return 0, false
	}
}

func (w *analyzerLlamaWorker) execute(ctx context.Context, req llamaRequest) map[string]any {
	failed := map[string]any{"id": req.ID, "failed": true}
	if ctx.Err() != nil || len(req.Prompt) == 0 {
		return failed
	}
	prompt := C.CString(req.Prompt)
	defer C.free(unsafe.Pointer(prompt))
	if req.Operation == "count" {
		var capacity C.int
		input := C.mux_analyzer_count(w.model, prompt, C.int(len(req.Prompt)), &capacity)
		if input <= 0 || ctx.Err() != nil {
			return failed
		}
		return map[string]any{"id": req.ID, "input_tokens": int(input), "context_tokens": int(capacity)}
	}
	shape, supported := analyzerOutputShape(req.Operation)
	if !supported || req.OutputTokens < 1 || req.OutputTokens > 1024 {
		return failed
	}
	output := make([]byte, 16*1024)
	n, err := llamaWithCancel(ctx, func(flag *C.struct_mux_analyzer_cancel) C.int {
		return C.mux_analyzer_generate(w.model, prompt, C.int(len(req.Prompt)), C.int(req.OutputTokens), shape,
			(*C.char)(unsafe.Pointer(&output[0])), C.int(len(output)), flag)
	})
	if err != nil || ctx.Err() != nil {
		return failed
	}
	if n <= 0 || int(n) > len(output) {
		switch n {
		case C.MUX_ANALYZER_GENERATE_CONTEXT_LIMIT:
			failed["failure"] = "context_limit"
		case C.MUX_ANALYZER_GENERATE_SETUP_FAILED:
			failed["failure"] = "generation_setup_failed"
		case C.MUX_ANALYZER_GENERATE_DECODE_FAILED:
			failed["failure"] = "generation_decode_failed"
		case C.MUX_ANALYZER_GENERATE_OUTPUT_BYTES, C.MUX_ANALYZER_GENERATE_OUTPUT_TOKENS:
			failed["failure"] = "generation_output_limit"
		}
		return failed
	}
	return map[string]any{"id": req.ID, "output": string(output[:int(n)])}
}

func provisionAnalyzerLlama(_ *api.Core, dataDir string, fd int) bool {
	descriptor, ok := approvedAnalyzerModel()
	return ok && installAnalyzerModelFD(dataDir, fd, descriptor) == nil
}

// loadAnalyzerFixtureCPU loads a single cached CPU plugin for an offline dynamic-library
// smoke. Production uses the statically registered CPU backend.
func loadAnalyzerFixtureCPU(path string) bool {
	if path != "" {
		value := C.CString(path)
		defer C.free(unsafe.Pointer(value))
		if C.ggml_backend_load(value) == nil {
			return false
		}
	}
	return C.ggml_backend_dev_count() == 1 &&
		C.ggml_backend_dev_type(C.ggml_backend_dev_get(0)) == C.GGML_BACKEND_DEVICE_TYPE_CPU
}

func approvedAnalyzerModel() (analyzerModelDescriptor, bool) {
	return parseAnalyzerModelDescriptor(analyzerApprovedSHA256, analyzerApprovedSize)
}
