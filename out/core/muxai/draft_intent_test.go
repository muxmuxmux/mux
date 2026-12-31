package muxai

import (
	"testing"

	"most/core/toolbroker"
)

func TestForegroundIntentPreservesExactDraftScopes(t *testing.T) {
	for _, tc := range []struct {
		scopes       []toolbroker.Scope
		save, delete bool
	}{
		{nil, false, false},
		{[]toolbroker.Scope{toolbroker.ScopeDraftsWrite}, false, false},
		{[]toolbroker.Scope{ScopeAssistantDraftSave}, true, false},
		{[]toolbroker.Scope{ScopeAssistantDraftDelete}, false, true},
		{[]toolbroker.Scope{ScopeAssistantDraftSave, ScopeAssistantDraftDelete}, true, true},
	} {
		intent := ForegroundIntent(tc.scopes)
		if intent.Allows(string(ScopeAssistantDraftSave)) != tc.save || intent.Allows(string(ScopeAssistantDraftDelete)) != tc.delete {
			t.Fatalf("got scopes %v; want save=%t, delete=%t", intent.Keys(), tc.save, tc.delete)
		}
	}
}
