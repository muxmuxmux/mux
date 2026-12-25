package muxai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"most/core/prompts"
)

// Estimator turns payload bytes into tokens. It starts at 4 bytes per token and calibrates
// against the input tokens providers report.
type Estimator struct {
	mu            sync.Mutex
	bytesPerToken float64
}

func (e *Estimator) ratio() float64 {
	if e.bytesPerToken <= 0 {
		return 4
	}
	return e.bytesPerToken
}

// Tokens estimates the tokens for n payload bytes.
func (e *Estimator) Tokens(n int) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return int(float64(n)/e.ratio()) + 1
}

// Observe records a provider-reported input token count for a payload of n bytes.
func (e *Estimator) Observe(n, tokens int) {
	if n <= 0 || tokens <= 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	r := float64(n) / float64(tokens)
	if r < 1 {
		r = 1
	}
	if e.bytesPerToken <= 0 {
		e.bytesPerToken = r
	} else {
		e.bytesPerToken = 0.7*e.bytesPerToken + 0.3*r
	}
}

func estimateBytes(instructions string, items []Item, tools []ToolDescriptor) int {
	n := len(instructions)
	for _, it := range items {
		n += len(it.Text) + len(it.Args) + len(it.Result) + len(it.Tool) + 64 + attachmentEstimateBytes(it.Attachment)
	}
	for _, d := range tools {
		n += len(d.Name) + len(d.Description) + len(d.Schema) + 32
	}
	return n
}

const compactThreshold = 0.8

// ErrCompactionUnavailable lets a scoped history reject a summary whose exact sources changed.
var ErrCompactionUnavailable = errors.New("the covered history is unavailable")

func (t *Turn) contextLimit() int {
	if t.ContextLimit > 0 {
		return t.ContextLimit
	}
	return defaultContextLimit
}

func (t *Turn) eligible(it Item) bool {
	if it.Hidden || it.Kind == KindReasoningSummary {
		return false
	}
	if t.Eligible != nil {
		return t.Eligible(it)
	}
	return true
}

// compactionValid reports whether a compaction entry can stand in for its span on this turn:
// every covered item still exists and is eligible, and the current account may receive them.
func (t *Turn) compactionValid(c Item, byID map[string]Item) bool {
	if c.Invalid || c.Hidden {
		return false
	}
	last, found := byID[c.CoversTo]
	if !found || !t.eligible(last) {
		return false
	}
	for _, id := range c.Sources {
		if !strings.HasPrefix(id, "item:") {
			continue
		}
		it, ok := byID[strings.TrimPrefix(id, "item:")]
		if !ok || !t.eligible(it) {
			return false
		}
	}
	return t.eligible(c)
}

// payload builds the model payload: the latest valid compaction entry in place of the items it
// covers, then every later eligible item. It compacts first when the estimate passes 0.8 of the
// context limit, or when force is set after a context-length error.
func (t *Turn) payload(ctx context.Context, st *loopState, items []Item, tools []ToolDescriptor, force bool) ([]Item, error) {
	for attempt := 0; ; attempt++ {
		p, coveredEnd := t.assemble(st, items)
		over := float64(t.Estimator.Tokens(estimateBytes(t.Instructions, p, tools))+t.MaxOutput) >
			compactThreshold*float64(t.contextLimit())
		if t.PreserveContext && over {
			return nil, &ProviderError{Class: ErrContextLength, Message: "Scoped evidence and tool results exceed the turn's context limit"}
		}
		if t.PreserveContext || attempt >= 2 || st.calls+1 >= t.maxCalls() {
			return p, nil
		}
		daySplit := 0
		if !over && !force {
			if st.calls == 0 && !t.Principal.Background && !t.Principal.ReadOnly {
				daySplit = t.dayCompactionSplit(items, coveredEnd)
			}
			if daySplit == 0 {
				return p, nil
			}
		}
		var previous *Item
		if coveredEnd >= 0 {
			previous = &p[0]
		}
		c, err := t.compact(ctx, st, items, previous, coveredEnd, daySplit, force)
		force = false
		if err != nil {
			if daySplit != 0 && ctx.Err() == nil {
				return p, nil
			}
			return nil, err
		}
		if c == nil {
			return p, nil // nothing more to compact
		}
		if err := t.Session.Append(ctx, *c); err != nil {
			if errors.Is(err, ErrCompactionUnavailable) {
				return p, nil
			}
			return nil, err
		}
		items = append(items, *c)
	}
}

func compactionTurnStart(item Item) bool {
	return item.Kind == KindUser && (item.Trust == TrustUserInstruction || item.HistoricalTurnStart)
}

func (t *Turn) dayCompactionSplit(items []Item, coveredEnd int) int {
	now := t.now()
	if t.Zone != nil {
		if zone := t.Zone(); zone != nil {
			now = now.In(zone)
		}
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
	turns, bytes, split := 0, 0, 0
	for i := coveredEnd + 1; i < len(items); i++ {
		item := items[i]
		if item.Kind == KindCompaction || !t.eligible(item) {
			continue
		}
		if compactionTurnStart(item) && (turns >= 8 || t.Estimator.Tokens(bytes) >= t.contextLimit()/8) {
			split = i
		}
		if item.TS == 0 || item.TS >= today {
			break
		}
		if compactionTurnStart(item) {
			turns++
		}
		bytes += estimateBytes("", items[i:i+1], nil)
	}
	return split
}

// assemble returns the payload and the index in items up to which the chosen compaction covers.
func (t *Turn) assemble(st *loopState, items []Item) ([]Item, int) {
	byID := map[string]Item{}
	pos := map[string]int{}
	for i, it := range items {
		byID[it.ID] = it
		pos[it.ID] = i
	}
	var summary *Item
	coveredEnd := -1
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Kind == KindCompaction && t.compactionValid(items[i], byID) {
			if end, ok := pos[items[i].CoversTo]; ok {
				c := items[i]
				summary, coveredEnd = &c, end
				break
			}
		}
	}
	var p []Item
	if summary != nil {
		p = append(p, *summary)
	}
	// A host card stored while tool calls waited for their results (a rule run or a scheduled
	// follow-up posting in the background) moves after those results, so a call is always followed
	// by its result, as providers require.
	open := map[string]bool{}
	var held []Item
	for i, it := range items {
		if i <= coveredEnd || it.Kind == KindCompaction || !t.eligible(it) {
			continue
		}
		switch it.Kind {
		case KindToolCall:
			open[it.CallID] = true
		case KindToolResult:
			if data, ok := st.restricted[it.CallID]; ok {
				it.Result = data
			}
			delete(open, it.CallID)
		case KindCard:
			if len(open) > 0 {
				held = append(held, it)
				continue
			}
		}
		p = append(p, it)
		if len(open) == 0 && len(held) > 0 {
			p, held = append(p, held...), nil
		}
	}
	return dropOrphans(append(p, held...)), coveredEnd
}

// dropOrphans removes a tool call whose result is not in the payload and a result whose call is
// not, so a cut never yields a malformed provider request.
func dropOrphans(p []Item) []Item {
	calls, results := map[string]bool{}, map[string]bool{}
	for _, it := range p {
		switch it.Kind {
		case KindToolCall:
			calls[it.CallID] = true
		case KindToolResult:
			results[it.CallID] = true
		}
	}
	out := p[:0:0]
	for _, it := range p {
		if (it.Kind == KindToolCall && !results[it.CallID]) || (it.Kind == KindToolResult && !calls[it.CallID]) {
			continue
		}
		out = append(out, it)
	}
	return out
}

var compactionUser = prompts.MustRender("muxai/compaction/request-user.mustache", nil)
var compactionSpanLabel = prompts.MustRender("muxai/compaction/includes/span-label.mustache", nil)

var summaryInstructions = prompts.MustRender("muxai/compaction/request.mustache", nil)

// compact summarizes the oldest uncompacted span (with the previous summary, if any) and returns
// the new compaction entry. It keeps the newest quarter of the budget uncompacted, or only the
// current turn when forced.
func (t *Turn) compact(ctx context.Context, st *loopState, items []Item, prev *Item, coveredEnd, daySplit int, force bool) (*Item, error) {
	keepTokens := t.contextLimit() / 4
	// Choose the split: walk back from the end keeping recent items within keepTokens.
	split := len(items)
	used := 0
	for i := len(items) - 1; i > coveredEnd; i-- {
		if items[i].Kind == KindCompaction || !t.eligible(items[i]) {
			continue
		}
		used += t.Estimator.Tokens(estimateBytes("", items[i:i+1], nil))
		if used > keepTokens {
			break
		}
		split = i
	}
	if daySplit > 0 {
		split = daySplit
	}
	// Preserve the current instruction even if it alone exceeds the tail budget.
	// On a context-length retry, drop as much older context as possible.
	for i := len(items) - 1; i > coveredEnd; i-- {
		if items[i].Kind == KindUser && (items[i].Trust == TrustUserInstruction || t.readOnlySubmission(items[i])) && t.eligible(items[i]) {
			if force || split > i {
				split = i
			}
			break
		}
	}
	// Never end the span between a call and its result: parallel calls are stored one after another
	// before their results, so keep the call of every result that stays.
	latest, callOf := map[string]int{}, map[int]int{}
	for i := coveredEnd + 1; i < len(items); i++ {
		switch items[i].Kind {
		case KindToolCall:
			latest[items[i].CallID] = i
		case KindToolResult:
			if call, ok := latest[items[i].CallID]; ok {
				callOf[i] = call
			}
		}
	}
	for i := len(items) - 1; i >= split; i-- {
		if call, ok := callOf[i]; ok {
			split = min(split, call)
		}
	}
	data := struct {
		PreviousSummary string            `json:"previous_summary,omitempty"`
		Items           []json.RawMessage `json:"items"`
	}{}
	if prev != nil {
		data.PreviousSummary = prev.Text
	}
	maxOutput := min(2000, max(1, t.contextLimit()/8))
	budget := t.contextLimit()
	if t.MaxTokens > 0 {
		budget = min(budget, t.MaxTokens-st.usage.InputTokens-st.usage.OutputTokens-max(t.MaxOutput, 1))
	}
	maxBytes := 0
	if provider, ok := t.Provider.(interface{ CompactionInputBytes() int }); ok {
		maxBytes = provider.CompactionInputBytes()
	}
	base, _ := json.Marshal(data)
	bytes := len(base) + len(summaryInstructions) + len(compactionSpanLabel) + len(compactionUser) + 512
	var ids []string
	whole := 0
	for i := coveredEnd + 1; i < split; i++ {
		it := items[i]
		if it.Kind == KindCompaction || !t.eligible(it) {
			continue
		}
		if compactionTurnStart(it) {
			whole = len(ids)
		}
		entry := map[string]any{"id": it.ID, "kind": it.Kind, "trust": it.Trust, "text": it.Text,
			"tool": it.Tool, "args": it.Args, "result": it.Result}
		if a := it.Attachment; a != nil {
			// The summary keeps an attachment's name and type, never its content.
			entry["attachment"] = map[string]any{"kind": a.Kind, "name": a.Name, "mime": a.Mime, "location": a.Location}
		}
		b, _ := json.Marshal(entry)
		bytes += len(b) + 1
		if t.Estimator.Tokens(bytes)+maxOutput > budget || (maxBytes > 0 && bytes > maxBytes) {
			// Fit a prefix of completed turns without clipping source text or splitting calls.
			data.Items, ids = data.Items[:whole], ids[:whole]
			break
		}
		data.Items = append(data.Items, b)
		ids = append(ids, it.ID)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	b, _ := json.Marshal(data)
	in := []Item{{ID: newID("cmp_"), Kind: KindCard, Trust: TrustUntrustedData, Text: compactionSpanLabel,
		Result: b}, {ID: newID("u_"), Kind: KindUser, Trust: TrustUserInstruction,
		Text: compactionUser}}
	var out []byte
	var done Event
	st.calls++
	err := t.Provider.Stream(ctx, Request{Instructions: summaryInstructions, Items: in, Model: t.Model,
		MaxOutput: maxOutput, Compaction: true}, func(ev Event) {
		switch ev.Type {
		case EventTextDelta:
			out = append(out, ev.Text...)
		case EventDone:
			done = ev
		}
	})
	if err != nil {
		return nil, err
	}
	st.usage.add(done.Usage)
	if strings.TrimSpace(string(out)) == "" {
		return nil, errors.New("compaction returned an empty summary")
	}
	var sources []string
	if prev != nil {
		sources = append(sources, prev.Sources...)
	}
	for _, id := range ids {
		sources = append(sources, "item:"+id)
	}
	return &Item{ID: newID("cmp_"), Kind: KindCompaction, Trust: TrustModelSummary, Text: string(out),
		CoversTo: ids[len(ids)-1], Sources: sources, AccountID: t.Principal.Account, Provider: t.Provider.Name(),
		Model: done.Model, ModelWithheld: done.Model == ""}, nil
}
