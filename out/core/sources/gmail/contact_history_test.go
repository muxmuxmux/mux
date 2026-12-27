package gmail

import (
	"context"
	"fmt"
	"testing"

	"most/core/sources/gmail/gmailtest"
)

func TestContactHistoryChecksExactPartiesBeforeStoringMail(t *testing.T) {
	h := newHarness(t, "")
	ctx := context.Background()
	peer := "alex@example.test"
	add := func(thread uint64, from, to, cc, id string, labels ...string) {
		h.f.Add(&gmailtest.Msg{ThrID: thread, Labels: labels, Raw: mkMail(from, to, cc, "History fixture", id, "", "Historical message")})
	}
	add(201, peer, me, "", "history-one@example.test", `\Inbox`)
	add(202, me, peer, "", "history-two@example.test", `\Sent`)
	add(203, "Unrelated <another@example.test>", me, "", "history-other@example.test", `\Inbox`)
	add(204, peer, me, "third@example.test", "history-group@example.test", `\Inbox`)
	add(205, "other-alex@example.test", me, "", "history-substring@example.test", `\Inbox`)
	if _, err := h.acc.PullContactHistory(ctx, []string{peer}, func() bool { return false }); err != nil || len(h.f.Searches()) != 0 {
		t.Fatalf("revoked scope contacted the fixture: %v, %v", h.f.Searches(), err)
	}
	for range 2 {
		if more, err := h.acc.PullContactHistory(ctx, []string{peer}, func() bool { return true }); err != nil || more {
			t.Fatalf("contact page: more=%v, error=%v", more, err)
		}
	}
	h.sink.mu.Lock()
	defer h.sink.mu.Unlock()
	if len(h.sink.added) != 2 {
		t.Fatalf("expected two exact messages across repeat requests, got %d", len(h.sink.added))
	}
	for _, it := range h.sink.added {
		p, err := DecodePayload(it.Payload)
		if err != nil || !p.ContactHistory || h.sink.notified[it.NativeID] {
			t.Fatalf("history notified or was not marked quiet: %v", err)
		}
	}
	if conv := h.conv(201); conv == nil || conv.UnreadCount != 0 {
		t.Fatalf("old unseen email changed Inbox unread: %+v", conv)
	}
}

func TestContactHistoryContinuesPastNonmatchingHeaders(t *testing.T) {
	h := newHarness(t, "")
	ctx := context.Background()
	peer := "alex@example.test"
	h.f.Add(&gmailtest.Msg{ThrID: 250, Labels: []string{`\Inbox`}, Raw: mkMail(peer, me, "", "Earlier fixture", "target@example.test", "", "Direct email")})
	for i := 0; i < contactHistoryCandidates; i++ {
		h.f.Add(&gmailtest.Msg{ThrID: uint64(251 + i), Labels: []string{`\Inbox`}, Raw: mkMail(peer, me, "group@example.test", "Fixture group", fmt.Sprintf("group-%d@example.test", i), "", "Group email")})
	}
	pull := func() bool {
		more, err := h.acc.PullContactHistory(ctx, []string{peer}, func() bool { return true })
		if err != nil {
			t.Fatal(err)
		}
		return more
	}
	if !pull() || len(h.sink.added) != 0 {
		t.Fatal("first page should decline the group candidates and retain an older cursor")
	}
	if pull() || len(h.sink.added) != 1 || h.conv(250) == nil {
		t.Fatal("second page should continue to the earlier one-to-one message")
	}
}
