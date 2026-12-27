package muxai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type matterNoticeRegistryFixture struct {
	*fakeRegistry
}

func (r matterNoticeRegistryFixture) List(context.Context, Principal) ([]ToolDescriptor, error) {
	return []ToolDescriptor{{Name: NotifyMatterTool, Class: ClassWrite, Action: "matter.write",
		Schema: json.RawMessage(`{"type":"object","properties":{"content":{"type":"string"}}}`)}}, nil
}

func TestMatterNoticeArgumentsRemainInTheLiveTurnOnly(t *testing.T) {
	const body = "One-off fictional notification text"
	args := `{"content":"` + body + `"}`
	m := newMockAPI(t, reply{calls: []scriptedCall{{"notice", "mux__notify_matter", args}}}, reply{text: "Done."})
	s := &memSession{}
	s.user("Notify me now")
	reg := matterNoticeRegistryFixture{&fakeRegistry{t: t}}
	turn := newTurn(adapters(m)["responses"], s, reg, "Notify me now")
	turn.Principal.Intent = IntentScope{Actions: map[string]bool{"matter.write": true}}
	result := turn.Run(context.Background())
	if result.Status != StatusAwaiting || result.Pending == nil || !strings.Contains(string(result.Pending.Args), body) {
		t.Fatal("the exact live notice was unavailable for its approval")
	}
	if call := s.last(KindToolCall); call == nil || strings.Contains(string(call.Args), body) {
		t.Fatal("the notification body reached stored tool history")
	}
	result = turn.Resume(context.Background(), *result.Pending, Approve)
	if result.Status != StatusCompleted || len(reg.sideEffects()) != 1 || !strings.Contains(reg.sideEffects()[0], body) {
		t.Fatal("approval did not dispatch the exact in-memory notice")
	}
	if len(turn.matterNoticeArgs) != 0 {
		t.Fatal("the completed notice retained its live arguments")
	}
	second, err := json.Marshal(m.requests()[1])
	if err != nil || strings.Contains(string(second), body) {
		t.Fatal("the notification body was sent back in the provider replay")
	}
}
