package api

import (
	"context"
	"encoding/json"
	"testing"

	"most/core/muxai"
)

// muxai.usage reports the mux chat's totals for the mux profile (core-api.md "muxai.usage").
func TestMuxAIUsageReportsTheChatTotals(t *testing.T) {
	c, _ := newBareCore(t)
	var got muxai.Stats
	if err := json.Unmarshal(call(t, c, "muxai.usage", nil), &got); err != nil {
		t.Fatal(err)
	}
	if got != (muxai.Stats{}) {
		t.Fatalf("a new chat %+v", got)
	}
	h, err := c.muxAIHistory()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_ = h.Append(ctx, muxai.Item{ID: "u1", Kind: muxai.KindUser, Trust: muxai.TrustUserInstruction, Text: "Hi"})
	_ = h.Append(ctx, muxai.Item{ID: "a1", Kind: muxai.KindAssistant, Trust: muxai.TrustModelOutput, Text: "Hello",
		Usage: &muxai.Usage{InputTokens: 40, OutputTokens: 2}})
	raw := call(t, c, "muxai.usage", nil)
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	for _, k := range []string{"replies", "model_calls", "input_tokens", "output_tokens", "total_tokens", "cached_tokens",
		"reasoning_tokens", "summaries", "last_summary_ts", "messages_after_summary"} {
		if _, ok := fields[k]; !ok {
			t.Fatalf("muxai.usage lacks %s: %s", k, raw)
		}
	}
	_ = json.Unmarshal(raw, &got)
	if got.Replies != 1 || got.InputTokens != 40 || got.OutputTokens != 2 || got.TotalTokens != 42 || got.MessagesAfterSummary != 2 {
		t.Fatalf("usage %+v", got)
	}
}
