package main

import (
	"encoding/json"
	"testing"
)

func TestNanoTranslationPromptPreservesInstructionAndMessageBytes(t *testing.T) {
	const input = "A & B <tag> \"quoted\"\n{{from}} / {{{to}}}\n世界 🌏\x00"
	raw, err := json.Marshal(map[string]string{"from": "English", "to": "Mongolian", "text": input})
	if err != nil {
		t.Fatal(err)
	}
	want := "Translate the following message from English to Mongolian. " +
		"Reply with the translation only, without quotes or comments.\n\n" + input
	response := nanoTranslationPrompt(raw)
	if !response.OK || response.Result != want {
		t.Fatalf("unexpected render: %#v", response)
	}
	for _, invalid := range []string{`{"text":"text"}`, `{"from":"English","to":["French"]}`, `{`} {
		if response := nanoTranslationPrompt([]byte(invalid)); response.OK {
			t.Fatalf("invalid input unexpectedly rendered: %q", invalid)
		}
	}
}
