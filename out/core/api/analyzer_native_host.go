package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
)

const (
	// AnalyzerForeground is an explicit user-requested opportunity while the host is visible.
	AnalyzerForeground = "foreground"
	// AnalyzerBackground is an automatic opportunity and requires a background-qualified engine.
	AnalyzerBackground = "background"
	// AnalyzerNativePromptByteLimit is the maximum UTF-8 prompt accepted by the native worker.
	AnalyzerNativePromptByteLimit = 14000
	// AnalyzerNativeReplyLimit allows for worst-case JSON escaping of bounded model output.
	AnalyzerNativeReplyLimit = 6*analyzerOutputByteLimit + 1024
)

type AnalyzerNativeModel string

const AnalyzerModelGranite33 = AnalyzerNativeModel("granite-3.3-2b-instruct")

var errAnalyzerNativeUnavailable = errors.New("native Analyzer runtime unavailable")

// AnalyzerNativeHost is a private process-local transport. The dispatcher enqueues promptly on
// the native host and returns whether it accepted the envelope. It must not route it through UI
// events, the socket, logging, or a provider endpoint.
type AnalyzerNativeHost struct {
	sendMu     sync.Mutex
	mu         sync.Mutex
	dispatch   func([]byte) bool
	background bool
	model      AnalyzerNativeModel
	generation uint64
	closed     bool
	quiescing  bool
	pending    *analyzerNativeTicket
}

// NativeAnalyzerHost is used by libmost's private native ABI, never by the Core dispatcher.
func (c *Core) NativeAnalyzerHost() *AnalyzerNativeHost { return &c.nativeAnalyzer }

type analyzerNativeTicket struct {
	id        string
	result    chan analyzerNativeResult
	cancelled bool
}

type analyzerNativeRequest struct {
	ID           string `json:"id"`
	Operation    string `json:"operation"`
	Prompt       string `json:"prompt,omitempty"`
	OutputTokens int    `json:"output_tokens,omitempty"`
}

type analyzerNativeResult struct {
	ID            string `json:"id"`
	InputTokens   int    `json:"input_tokens,omitempty"`
	ContextTokens int    `json:"context_tokens,omitempty"`
	Output        string `json:"output,omitempty"`
	Failed        bool   `json:"failed,omitempty"`
	Failure       string `json:"failure,omitempty"`
	interrupted   error
}

type analyzerNativeRuntime struct {
	host       *AnalyzerNativeHost
	mode       string
	model      AnalyzerNativeModel
	generation uint64
}

// Register replaces the verified native transport, invalidating any previous outstanding ticket.
// Only the dedicated native ABI owns a production instance.
func (h *AnalyzerNativeHost) Register(dispatch func([]byte) bool, background bool) bool {
	return h.RegisterModel(dispatch, background, "")
}

// RegisterModel identifies a model only after its packaged artifact has been verified and loaded.
func (h *AnalyzerNativeHost) RegisterModel(dispatch func([]byte) bool, background bool, model AnalyzerNativeModel) bool {
	if model != AnalyzerModelGranite33 {
		model = ""
	}
	return h.replace(dispatch, background, model, false)
}

func (h *AnalyzerNativeHost) close() {
	h.replace(nil, false, "", true)
}

func (h *AnalyzerNativeHost) replace(dispatch func([]byte) bool, background bool, model AnalyzerNativeModel, closing bool) bool {
	h.sendMu.Lock()
	defer h.sendMu.Unlock()
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return false
	}
	h.closed = closing
	previous, ticket := h.dispatch, h.pending
	h.pending = nil
	h.dispatch, h.background, h.model = dispatch, background, model
	h.generation++
	h.mu.Unlock()
	if ticket != nil && !ticket.cancelled {
		ticket.result <- analyzerNativeResult{interrupted: errAnalyzerNativeUnavailable}
		wire, _ := json.Marshal(analyzerNativeRequest{ID: ticket.id, Operation: "cancel"})
		previous(wire)
	}
	return true
}

func (h *AnalyzerNativeHost) cancelActive(reason error) {
	h.sendMu.Lock()
	defer h.sendMu.Unlock()
	h.mu.Lock()
	ticket, dispatch := h.pending, h.dispatch
	if ticket == nil || ticket.cancelled {
		h.mu.Unlock()
		return
	}
	ticket.cancelled = true
	h.mu.Unlock()
	ticket.result <- analyzerNativeResult{interrupted: reason}
	wire, _ := json.Marshal(analyzerNativeRequest{ID: ticket.id, Operation: "cancel"})
	dispatch(wire)
}

func (h *AnalyzerNativeHost) BackgroundReady() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.availableLocked(AnalyzerBackground)
}

func (h *AnalyzerNativeHost) GraniteReady() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.availableLocked(AnalyzerForeground) && h.model == AnalyzerModelGranite33
}

func (h *AnalyzerNativeHost) GenerateChat(ctx context.Context, prompt string, limit int) (string, error) {
	h.mu.Lock()
	if !h.availableLocked(AnalyzerForeground) || h.model != AnalyzerModelGranite33 {
		h.mu.Unlock()
		return "", errAnalyzerNativeUnavailable
	}
	runtime := analyzerNativeRuntime{host: h, mode: AnalyzerForeground, model: h.model, generation: h.generation}
	h.mu.Unlock()
	return runtime.generate(ctx, "generate_chat", prompt, limit)
}

func (h *AnalyzerNativeHost) Idle() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pending == nil && !h.quiescing
}

// SetQuiescing spans native dispatcher removal through the physical worker join.
func (h *AnalyzerNativeHost) SetQuiescing(quiescing bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.quiescing = quiescing
}

func (h *AnalyzerNativeHost) engineFor(mode string) (analyzerRuntimeEngine, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.availableLocked(mode) {
		return analyzerRuntimeEngine{}, errAnalyzerNativeUnavailable
	}
	return analyzerRuntimeEngine{runtime: analyzerNativeRuntime{host: h, mode: mode, model: h.model, generation: h.generation}}, nil
}

func (h *AnalyzerNativeHost) availableLocked(mode string) bool {
	return h.dispatch != nil && (mode == AnalyzerForeground || mode == AnalyzerBackground && h.background)
}

// Complete accepts only one matching live ticket. An expired ticket can be acknowledged to
// release admission, but its output never reaches Core.
func (h *AnalyzerNativeHost) Complete(raw []byte) bool {
	if len(raw) > AnalyzerNativeReplyLimit {
		return false
	}
	var result analyzerNativeResult
	if json.Unmarshal(raw, &result) != nil || result.ID == "" || len(result.Output) > analyzerOutputByteLimit {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pending == nil || h.pending.id != result.ID {
		return false
	}
	ticket := h.pending
	h.pending = nil
	if ticket.cancelled {
		return false
	}
	ticket.result <- result
	return true
}

func (r analyzerNativeRuntime) exchange(ctx context.Context, req analyzerNativeRequest) (analyzerNativeResult, error) {
	if err := ctx.Err(); err != nil {
		return analyzerNativeResult{}, err
	}
	if len(req.Prompt) > AnalyzerNativePromptByteLimit {
		return analyzerNativeResult{}, errAnalyzerContextLimit
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return analyzerNativeResult{}, err
	}
	req.ID = hex.EncodeToString(id[:])
	ticket := &analyzerNativeTicket{id: req.ID, result: make(chan analyzerNativeResult, 1)}
	h := r.host
	h.sendMu.Lock()
	h.mu.Lock()
	if !h.availableLocked(r.mode) || h.generation != r.generation || h.pending != nil {
		h.mu.Unlock()
		h.sendMu.Unlock()
		return analyzerNativeResult{}, errAnalyzerNativeUnavailable
	}
	dispatch := h.dispatch
	h.pending = ticket
	h.mu.Unlock()

	wire, err := json.Marshal(req)
	accepted := err == nil && dispatch(wire)
	h.sendMu.Unlock()
	if !accepted {
		h.mu.Lock()
		if h.pending == ticket {
			h.pending = nil
		}
		h.mu.Unlock()
		return analyzerNativeResult{}, errAnalyzerNativeUnavailable
	}
	select {
	case result := <-ticket.result:
		if err := ctx.Err(); err != nil {
			return analyzerNativeResult{}, err
		}
		if result.interrupted != nil {
			return analyzerNativeResult{}, result.interrupted
		}
		if result.Failed {
			if req.Operation != "count" {
				switch analyzerNativeGenerationError(result.Failure) {
				case "context_limit":
					return analyzerNativeResult{}, errAnalyzerContextLimit
				case analyzerGenerationSetup, analyzerGenerationDecode, analyzerGenerationOutputLimit:
					return analyzerNativeResult{}, analyzerNativeGenerationError(result.Failure)
				}
			}
			return analyzerNativeResult{}, errors.New("native Analyzer request failed")
		}
		return result, nil
	case <-ctx.Done():
		h.sendMu.Lock()
		defer h.sendMu.Unlock()
		h.mu.Lock()
		cancel := h.pending == ticket
		if cancel {
			ticket.cancelled = true
		}
		h.mu.Unlock()
		if cancel {
			wire, _ := json.Marshal(analyzerNativeRequest{ID: req.ID, Operation: "cancel"})
			// Keep admission closed until the host acknowledges the abandoned work or detaches.
			dispatch(wire)
		}
		return analyzerNativeResult{}, ctx.Err()
	}
}

func (r analyzerNativeRuntime) Count(ctx context.Context, prompt string) (int, int, error) {
	out, err := r.exchange(ctx, analyzerNativeRequest{Operation: "count", Prompt: prompt})
	if err == nil && (out.Output != "" || out.InputTokens <= 0 || out.ContextTokens <= 0) {
		err = errors.New("invalid native Analyzer token count")
	}
	return out.InputTokens, out.ContextTokens, err
}

func (r analyzerNativeRuntime) Generate(ctx context.Context, prompt string, limit int) (string, error) {
	return r.generate(ctx, "generate", prompt, limit)
}

func (r analyzerNativeRuntime) GenerateTracking(ctx context.Context, prompt string, limit int) (string, error) {
	return r.generate(ctx, "generate_tracking", prompt, limit)
}

func (r analyzerNativeRuntime) GenerateTargeted(ctx context.Context, prompt string, limit int) (string, error) {
	return r.generate(ctx, "generate_trigger", prompt, limit)
}

func (r analyzerNativeRuntime) GenerateFollowupSync(ctx context.Context, prompt string, limit int) (string, error) {
	return r.generate(ctx, "generate_followup_sync", prompt, limit)
}

func (r analyzerNativeRuntime) generate(ctx context.Context, operation, prompt string, limit int) (string, error) {
	if limit <= 0 || limit > analyzerOutputTokenLimit {
		return "", errors.New("invalid native Analyzer generation limit")
	}
	out, err := r.exchange(ctx, analyzerNativeRequest{Operation: operation, Prompt: prompt, OutputTokens: limit})
	if err == nil && (out.Output == "" || out.InputTokens != 0 || out.ContextTokens != 0) {
		err = errors.New("invalid native Analyzer generation result")
	}
	return out.Output, err
}
