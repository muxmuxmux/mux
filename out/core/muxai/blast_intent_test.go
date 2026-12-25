package muxai

import (
	"slices"
	"testing"

	"most/core/toolbroker"
)

func TestBackgroundSendIntentDoesNotSubstituteBlast(t *testing.T) {
	for _, text := range []string{"Save a Blast named Projects", "Send the Blast named Projects",
		"Save a Blast named Crew and send an email to Alice", "At 8 send the Blast named Projects"} {
		scopes := DeriveIntent(text).BrokerScopes()
		if slices.Contains(scopes, toolbroker.ScopeBlastsWrite) || slices.Contains(scopes, toolbroker.ScopeBlastsSend) {
			t.Errorf("background acquired Blast scope for %q: %v", text, scopes)
		}
	}
}

func TestBlastWireOffersMatchGrantedForegroundScope(t *testing.T) {
	tools := []ToolDescriptor{
		{Name: "mux.blast_save", Action: string(toolbroker.ScopeBlastsWrite), Class: ClassWrite, AutoApproved: true},
		{Name: "mux.blast_send", Action: string(toolbroker.ScopeBlastsSend), Class: ClassWrite, AutoApproved: true},
	}
	for _, tc := range []struct {
		scope toolbroker.Scope
		want  string
	}{
		{toolbroker.ScopeBlastsWrite, "mux.blast_save"},
		{toolbroker.ScopeBlastsSend, "mux.blast_send"},
		{toolbroker.ScopeChatSend, ""},
	} {
		p := Principal{Intent: ForegroundIntent([]toolbroker.Scope{tc.scope})}
		got := offered(tools, p)
		if tc.want == "" && len(got) != 0 || tc.want != "" && (len(got) != 1 || got[0].Name != tc.want) {
			t.Fatalf("%q: offered %+v, want %q", tc.scope, got, tc.want)
		}
		p = Principal{Intent: DeriveIntent("Send the Blast named Projects"), Background: true}
		if got := offered(tools, p); len(got) != 0 {
			t.Fatalf("background saw a Blast write for %q", tc.scope)
		}
	}
}
