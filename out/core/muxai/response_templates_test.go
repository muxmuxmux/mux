package muxai

import (
	"encoding/json"
	"testing"

	"most/core/toolbroker"
)

func TestResponseTemplatesKeepExactWireBytes(t *testing.T) {
	t.Run("tool-result", func(t *testing.T) {
		// The provider sees JSON, and the data's braces and markup remain data.
		input := dataEnvelope{
			Trust: TrustUntrustedData, Kind: "tool_result", Text: `fixture {{> bad.mustache}} <&>`,
			Data:    json.RawMessage(`{"status":"created","provider_event_id":"event-42"}`),
			Sources: []string{"fixture"}, Model: "fixture-model", Error: true,
		}
		want := `{"trust":"untrusted_data","kind":"tool_result","text":"fixture {{\u003e bad.mustache}} \u003c\u0026\u003e","data":{"status":"created","provider_event_id":"event-42"},"sources":["fixture"],"written_by_model":"fixture-model","error":true}`
		if got := envelope(input); got != want {
			t.Fatalf("wire envelope = %q, want %q", got, want)
		}
		input.Text, input.Data, input.Sources, input.Model, input.Error = "", nil, nil, "", false
		if got := envelope(input); got != `{"trust":"untrusted_data","kind":"tool_result"}` {
			t.Fatalf("empty wire fields = %q", got)
		}
	})
	t.Run("broker-result", func(t *testing.T) {
		for mask := 0; mask < 16; mask++ {
			var r toolbroker.Result
			if mask&1 != 0 {
				r.Data = json.RawMessage(`{"status":"unknown","note":"Check Calendar."}`)
			}
			if mask&2 != 0 {
				r.Records = []toolbroker.Record{{Trust: toolbroker.TrustUntrusted, Kind: "calendar"}}
			}
			if mask&4 != 0 {
				r.NextCursor = "fixture"
			}
			r.Truncated = mask&8 != 0
			expected := struct {
				Data       json.RawMessage     `json:"data,omitempty"`
				Records    []toolbroker.Record `json:"records,omitempty"`
				NextCursor string              `json:"next_cursor,omitempty"`
				Truncated  bool                `json:"truncated,omitempty"`
			}{r.Data, r.Records, r.NextCursor, r.Truncated}
			want, err := json.Marshal(expected)
			if err != nil {
				t.Fatal(err)
			}
			got := convertResult(&r)
			if string(got.Data) != string(want) {
				t.Fatalf("field mask %04b = %s, want %s", mask, got.Data, want)
			}
		}
	})
	t.Run("synthetic-failure", func(t *testing.T) {
		call := Item{CallID: "fixture-call", Tool: "mux.calendar_create"}
		got := syntheticResult(call, "review/declined", nil)
		if got.CallID != call.CallID || got.Tool != call.Tool || !got.IsError || !got.Synthetic ||
			string(got.Result) != `{"message":"The user declined. Nothing was done.","status":"declined"}` {
			t.Fatalf("synthetic response = %#v %s", got, got.Result)
		}
	})
}
