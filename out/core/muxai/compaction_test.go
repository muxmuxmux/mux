package muxai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func longHistory(s *memSession, n int) {
	for i := 0; i < n; i++ {
		s.items = append(s.items,
			Item{ID: "u" + string(rune('a'+i)), Kind: KindUser, Trust: TrustUserInstruction, Text: strings.Repeat("question ", 200)},
			Item{ID: "m" + string(rune('a'+i)), Kind: KindAssistant, Trust: TrustModelOutput, Text: strings.Repeat("answer ", 200)})
	}
}

func TestCompactionKeepsTodayAndTheCurrentTurnVerbatim(t *testing.T) {
	zone := time.FixedZone("local", -5*60*60)
	now := time.Date(2026, time.January, 2, 11, 0, 0, 0, zone)
	yesterday := time.Date(2026, time.January, 1, 23, 0, 0, 0, zone).UnixMilli()
	for _, tc := range []struct {
		name   string
		time   int64
		budget int
		fail   bool
		calls  int
	}{
		{"older local day", yesterday, 2, false, 2},
		{"same local day", now.Add(-time.Hour).UnixMilli(), 2, false, 1},
		{"reply only budget", yesterday, 1, false, 1},
		{"optional compaction failure", yesterday, 2, true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &memSession{}
			for i := 0; i < 8; i++ {
				s.items = append(s.items,
					Item{ID: newID("u_"), TS: tc.time, Kind: KindUser, Trust: TrustUserInstruction, Text: "Earlier question"},
					Item{ID: newID("a_"), TS: tc.time, Kind: KindAssistant, Trust: TrustModelOutput, Text: "Earlier answer"})
			}
			s.items = append(s.items,
				Item{ID: "today", TS: now.Add(-time.Minute).UnixMilli(), Kind: KindUser, Trust: TrustUserInstruction, Text: "Today’s message"},
				Item{ID: "current", TS: now.UnixMilli(), Kind: KindUser, Trust: TrustUserInstruction, Text: "Keep my exact question"})
			replies := []reply{{text: "Answer"}}
			if tc.calls == 2 {
				summary := reply{text: "Saved\n\nsummary."}
				if tc.fail {
					summary = reply{status: 400, code: "bad_request"}
				}
				replies = append([]reply{summary}, replies...)
			}
			m := newMockAPI(t, replies...)
			turn := newTurn(adapters(m)["responses"], s, &fakeRegistry{t: t}, "Keep my exact question")
			turn.Now, turn.Zone, turn.MaxCalls = func() time.Time { return now.UTC() }, func() *time.Location { return zone }, tc.budget
			result := turn.Run(context.Background())
			if result.Status != StatusCompleted || result.Calls != tc.calls {
				t.Fatalf("turn = %+v", result)
			}
			requests := m.requests()
			main := mustJSON(requests[len(requests)-1])
			if !strings.Contains(main, "Keep my exact question") || !strings.Contains(main, "Today’s message") {
				t.Fatalf("missing verbatim recent messages: %s", main)
			}
			if tc.calls == 2 {
				span := mustJSON(requests[0])
				if strings.Contains(span, "Keep my exact question") || strings.Contains(span, "Today’s message") || !strings.Contains(span, "Earlier question") {
					t.Fatalf("unexpected compaction span: %s", span)
				}
			}
			marker := s.last(KindCompaction)
			if tc.calls == 2 && !tc.fail {
				if marker == nil || marker.Text != "Saved\n\nsummary." || len(marker.Sources) != 16 || strings.Contains(main, "Earlier question") {
					t.Fatalf("marker = %+v, request = %s", marker, main)
				}
			} else if marker != nil || !strings.Contains(main, "Earlier question") {
				t.Fatalf("unexpected marker or missing history: %+v", marker)
			}
		})
	}
}

func TestCompactionAtThreshold(t *testing.T) {
	for name := range adapters(newMockAPI(t)) {
		t.Run(name, func(t *testing.T) {
			m := newMockAPI(t,
				reply{text: "Summary of the early chat [item:ua].", model: "sum-model"},
				reply{text: "Here is the answer.", model: "main-model"},
			)
			s := &memSession{}
			longHistory(s, 10) // ~30 KB
			s.user("And now?")
			controlAPI := newMockAPI(t, reply{text: "Here is the answer.", model: "main-model"})
			controlSession := &memSession{items: append([]Item(nil), s.items...)}
			control := newTurn(adapters(controlAPI)[name], controlSession, &fakeRegistry{t: t}, "And now?")
			if res := control.Run(context.Background()); res.Status != StatusCompleted || res.Calls != 1 {
				t.Fatalf("full-history control did not complete in one call: %+v", res)
			}
			baseline := mustJSON(controlAPI.requests()[0])
			if controlSession.last(KindCompaction) != nil || strings.Count(baseline, "question ") != 2000 {
				t.Fatal("control must retain the full synthetic history")
			}

			turn := newTurn(adapters(m)[name], s, &fakeRegistry{t: t}, "And now?")
			turn.ContextLimit = 6000
			res := turn.Run(context.Background())
			if res.Status != StatusCompleted {
				t.Fatalf("%s %v", res.Status, res.Err)
			}
			c := s.last(KindCompaction)
			if c == nil || c.Trust != TrustModelSummary || c.Model != "sum-model" || len(c.Sources) == 0 {
				t.Fatalf("compaction entry %+v", c)
			}
			// Originals stay in the Store; only the payload uses the summary.
			items, _ := s.Items(context.Background())
			if len(items) < 22 {
				t.Fatalf("history shrank to %d", len(items))
			}
			reqs := m.requests()
			if len(reqs) != 2 {
				t.Fatalf("got %d requests, want one summary and one reply", len(reqs))
			}
			summary, main := mustJSON(reqs[0]), mustJSON(reqs[1])
			if quoted := strings.Count(summary, "question "); quoted <= 0 || quoted >= 2000 || strings.Contains(summary, "And now?") {
				t.Fatalf("summarizer did not receive a bounded older span: %d question repetitions", quoted)
			}
			if !strings.Contains(main, "history_summary") {
				t.Fatal("payload lacks the summary")
			}
			if !strings.Contains(main, "And now?") || !strings.Contains(main, "Summary of the early chat [item:ua].") {
				t.Fatal("payload lacks the current turn or saved summary text")
			}
			if len(main) >= len(baseline) {
				t.Fatalf("reply payload did not shrink against full history: %d versus %d bytes", len(main), len(baseline))
			}
		})
	}
}

func TestCompactionAfterContextLengthError(t *testing.T) {
	m := newMockAPI(t,
		reply{status: 400, code: "context_length_exceeded"},
		reply{text: "Short summary."},
		reply{text: "Answer."},
	)
	s := &memSession{}
	longHistory(s, 10)
	s.user("Next?")
	res := newTurn(adapters(m)["responses"], s, &fakeRegistry{t: t}, "Next?").Run(context.Background())
	if res.Status != StatusCompleted {
		t.Fatalf("%s %v", res.Status, res.Err)
	}
	if s.last(KindCompaction) == nil {
		t.Fatal("no compaction after a context-length error")
	}
}

func TestCompactionInvalidatedByDeletion(t *testing.T) {
	s := &memSession{}
	longHistory(s, 3)
	s.items = append(s.items, Item{ID: "cmp", Kind: KindCompaction, Trust: TrustModelSummary, Text: "old summary",
		CoversTo: "mb", Sources: []string{"item:ua", "item:ma", "item:ub", "item:mb"}})
	turn := &Turn{Estimator: &Estimator{}}
	st := &loopState{restricted: map[string]json.RawMessage{}}
	p, end := turn.assemble(st, s.items)
	if end != 3 || p[0].ID != "cmp" {
		t.Fatalf("valid summary not used: end %d first %s", end, p[0].ID)
	}
	s.items[1].Hidden = true // the user deleted message "ma"
	p, end = turn.assemble(st, s.items)
	if end != -1 || p[0].ID == "cmp" {
		t.Fatal("summary covering a deleted message was still used")
	}
	for _, it := range p {
		if it.ID == "ma" {
			t.Fatal("deleted message in payload")
		}
	}
}

func TestCompactionNotReusedAcrossIneligibleAccount(t *testing.T) {
	s := &memSession{}
	longHistory(s, 2)
	s.items = append(s.items, Item{ID: "cmp", Kind: KindCompaction, Trust: TrustModelSummary, Text: "s",
		CoversTo: "ma", Sources: []string{"item:ua", "item:ma"}, AccountID: "old"})
	turn := &Turn{Estimator: &Estimator{}, Eligible: func(it Item) bool { return it.ID != "ua" }}
	p, end := turn.assemble(&loopState{restricted: map[string]json.RawMessage{}}, s.items)
	if end != -1 {
		t.Fatal("summary reused although the new account may not receive its span")
	}
	for _, it := range p {
		if it.ID == "ua" {
			t.Fatal("ineligible item in payload")
		}
	}
}

func TestEstimatorCalibrates(t *testing.T) {
	e := &Estimator{}
	if e.Tokens(4000) != 1001 {
		t.Fatal(e.Tokens(4000))
	}
	e.Observe(4000, 2000)
	if got := e.Tokens(4000); got != 2001 {
		t.Fatalf("calibrated %d", got)
	}
}

// A host card stored between a tool call and its result (a rule run or a scheduled follow-up
// posting in the background) moves after the result in the payload, so every call is directly
// followed by its result.
func TestHostCardWhileCallsOpenMovesAfterTheirResults(t *testing.T) {
	turn := &Turn{}
	items := []Item{
		{ID: "u1", Kind: KindUser, Trust: TrustUserInstruction, Text: "In 2 hours check my mail"},
		{ID: "t1", Kind: KindToolCall, CallID: "c1", Tool: "mux.schedule_followup"},
		{ID: "t2", Kind: KindToolCall, CallID: "c2", Tool: "mux.search_email"},
		{ID: "card1", Kind: KindCard, Trust: TrustHostCard, Text: "Follow-up set"},
		{ID: "r1", Kind: KindToolResult, CallID: "c1"},
		{ID: "card2", Kind: KindCard, Trust: TrustHostCard, Text: "Rule run"},
		{ID: "r2", Kind: KindToolResult, CallID: "c2"},
		{ID: "a1", Kind: KindAssistant, Text: "Done."},
		{ID: "card3", Kind: KindCard, Trust: TrustHostCard, Text: "Later card"},
	}
	p, _ := turn.assemble(&loopState{restricted: map[string]json.RawMessage{}}, items)
	var ids []string
	for _, it := range p {
		ids = append(ids, it.ID)
	}
	if got := strings.Join(ids, ","); got != "u1,t1,t2,r1,r2,card1,card2,a1,card3" {
		t.Fatalf("payload order %s", got)
	}
}

// A summary that ends among parallel calls would hide one call's result from both the summary and
// the payload, so the calls and results of one response stay together.
func TestCompactionKeepsParallelCallsWithTheirResults(t *testing.T) {
	big := json.RawMessage(`"` + strings.Repeat("x", 1600) + `"`)
	for _, result := range []string{"small", "large"} {
		t.Run(result+" results", func(t *testing.T) {
			first, second := big, big
			if result == "small" {
				first = json.RawMessage(`"first"`)
			}
			s := &memSession{}
			s.items = append(s.items,
				Item{ID: "u", Kind: KindUser, Trust: TrustUserInstruction, Text: "Hello"},
				Item{ID: "m", Kind: KindAssistant, Trust: TrustModelOutput, Text: "Hi."},
				Item{ID: "q", Kind: KindUser, Trust: TrustUserInstruction, Text: "Look up both"},
				Item{ID: "t1", Kind: KindToolCall, CallID: "c1", Tool: "mux.echo", Args: big},
				Item{ID: "t2", Kind: KindToolCall, CallID: "c2", Tool: "mux.echo", Args: json.RawMessage(`{}`)},
				Item{ID: "r1", Kind: KindToolResult, CallID: "c1", Tool: "mux.echo", Result: first},
				Item{ID: "r2", Kind: KindToolResult, CallID: "c2", Tool: "mux.echo", Result: second},
				Item{ID: "a", Kind: KindAssistant, Trust: TrustModelOutput, Text: "Found both."})
			s.user("Thanks")
			m := newMockAPI(t, reply{text: "Summary."})
			turn := newTurn(adapters(m)["responses"], s, &fakeRegistry{t: t}, "Thanks")
			turn.Estimator = &Estimator{}
			// The newest quarter, about 600 tokens, reaches back into the calls.
			turn.ContextLimit = 2400
			c, err := turn.compact(context.Background(), &loopState{}, s.items, nil, -1, 0, false)
			if err != nil || c == nil {
				t.Fatalf("compaction = %+v, %v", c, err)
			}
			covered := map[string]bool{}
			for _, id := range c.Sources {
				covered[strings.TrimPrefix(id, "item:")] = true
			}
			for _, id := range []string{"t2", "r1", "r2"} {
				if covered[id] != covered["t1"] {
					t.Fatalf("the summary splits one response's calls: %v", c.Sources)
				}
			}
		})
	}
}

type longPromptProvider struct {
	t       *testing.T
	prompt  string
	summary int
	main    int
}

func (p *longPromptProvider) Name() string { return "synthetic" }

func (p *longPromptProvider) Stream(_ context.Context, req Request, emit func(Event)) error {
	if req.Instructions == summaryInstructions {
		p.summary++
		for _, it := range req.Items {
			if strings.Contains(string(it.Result), "FINAL-CHUNK") {
				p.t.Fatal("the current prompt was sent for summarization")
			}
		}
		emit(Event{Type: EventTextDelta, Text: "Older conversation summary"})
		emit(Event{Type: EventDone})
		return nil
	}
	p.main++
	for _, it := range req.Items {
		if it.Kind == KindUser && it.Text == p.prompt {
			return &ProviderError{Class: ErrContextLength, Message: "synthetic model context limit"}
		}
	}
	p.t.Fatal("the complete prompt did not reach the model request")
	return nil
}

func TestLongCurrentPromptStaysVerbatimAtContextLimit(t *testing.T) {
	s := &memSession{}
	longHistory(s, 2)
	prompt := strings.Repeat("synthetic words ", 3000) + "FINAL-CHUNK"
	s.user(prompt)
	provider := &longPromptProvider{t: t, prompt: prompt}
	turn := newTurn(provider, s, &fakeRegistry{t: t}, prompt)
	turn.ContextLimit = 4096
	res := turn.Run(context.Background())
	if res.Status != StatusFailed || !IsClass(res.Err, ErrContextLength) {
		t.Fatalf("expected an explicit context error, got %s %v", res.Status, res.Err)
	}
	if provider.summary < 1 || provider.main < 1 {
		t.Fatalf("summary calls %d, prompt calls %d", provider.summary, provider.main)
	}
	if got := s.last(KindUser); got == nil || got.Text != prompt {
		t.Fatal("the original prompt was not preserved in history")
	}
}
