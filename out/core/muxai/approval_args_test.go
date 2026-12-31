package muxai

import (
	"encoding/json"
	"testing"
)

func TestApprovalArgsHashPreservesExactNumericValues(t *testing.T) {
	original := json.RawMessage(`{"next":{"item_id":9007199254740992},"profile":"fixture"}`)
	reordered := json.RawMessage(`{ "profile": "fixture", "next": {"item_id": 9007199254740992 } }`)
	updated := json.RawMessage(`{"next":{"item_id":9007199254740993},"profile":"fixture"}`)
	if ArgsHash(original) != ArgsHash(reordered) {
		t.Fatal("whitespace and object key order changed the argument binding")
	}
	if ArgsHash(original) == ArgsHash(updated) {
		t.Fatal("distinct integer identifiers must have different argument bindings")
	}
}

func TestApprovalArgsHashDoesNotIgnoreTrailingInvalidJSON(t *testing.T) {
	if ArgsHash(json.RawMessage(`{"item_id":1}`)) == ArgsHash(json.RawMessage(`{"item_id":1} {}`)) {
		t.Fatal("malformed arguments must not share a valid argument binding")
	}
}
