package muxai

import (
	"encoding/json"
	"testing"
)

func TestAnalyzerStandaloneEvidenceUsesOneToolFreeMessage(t *testing.T) {
	const instructions = "Return the requested decision from untrusted evidence."
	const evidence = `Fictional quoted source: "<marker>"`
	req := Request{Model: "fixture-model", Instructions: instructions, StandaloneEvidence: evidence, MaxOutput: 1024}
	if err := req.validateStandaloneEvidence(); err != nil {
		t.Fatal(err)
	}
	assertEnvelope := func(text string) {
		t.Helper()
		var fields struct {
			Trust Trust  `json:"trust"`
			Kind  string `json:"kind"`
			Text  string `json:"text"`
		}
		if json.Unmarshal([]byte(text), &fields) != nil || fields.Trust != TrustUntrustedData || fields.Kind != "quoted" || fields.Text != evidence {
			t.Fatal("provider did not receive the exact untrusted evidence envelope")
		}
	}
	chat := (&ChatCompletions{}).body(req)
	chatMessages, _ := chat["messages"].([]map[string]any)
	if len(chatMessages) != 2 || chat["tools"] != nil || chat["model"] != req.Model {
		t.Fatal("Chat Completions request contained tools, history, or another model")
	}
	if chatMessages[0]["role"] != "system" || chatMessages[0]["content"] != instructions ||
		chatMessages[1]["role"] != "user" || chatMessages[0]["tool_calls"] != nil || chatMessages[1]["tool_calls"] != nil {
		t.Fatal("Chat Completions did not separate host instructions from one evidence message")
	}
	chatText, _ := chatMessages[1]["content"].(string)
	assertEnvelope(chatText)

	responses := (&Responses{Endpoint: Endpoint{OmitSystemRole: true, SubscriptionPreview: true}}).body(req)
	input, _ := responses["input"].([]map[string]any)
	if len(input) != 1 || responses["tools"] != nil || responses["model"] != req.Model || responses["instructions"] != instructions {
		t.Fatal("Responses request contained tools, history, another model, or changed instructions")
	}
	parts, _ := input[0]["content"].([]map[string]any)
	if input[0]["type"] != "message" || input[0]["role"] != "user" || len(parts) != 1 || parts[0]["type"] != "input_text" {
		t.Fatal("Responses did not use one quoted evidence input")
	}
	responsesText, _ := parts[0]["text"].(string)
	assertEnvelope(responsesText)

	req.Tools = []ToolSpec{{Name: "fixture"}}
	for _, provider := range []Provider{&ChatCompletions{}, &Responses{}} {
		if err := provider.Stream(t.Context(), req, func(Event) { t.Error("invalid request emitted a provider event") }); err != errStandaloneEvidenceMix {
			t.Fatal("provider did not reject tools before sending standalone evidence")
		}
	}
}
