package gmail

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	"most/core/sources/gmail/gmailtest"
	"most/core/store"
)

// TestLookbackStoresOnlyMatchesOnce: the targeted lookback searches with X-GM-RAW, stores only the
// matching messages, silently and once, and skips what is already stored (tracking.md "Lookback").
func TestLookbackStoresOnlyMatchesOnce(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, "")
	f := h.f
	f.Add(&gmailtest.Msg{ThrID: 10, Labels: []string{`\Inbox`}, Raw: mkMail(`Example Air <info@air.example.com>`, me, "", "Your itinerary", "b1@air.example.com", "",
		"Booking reference: QX7K2B")})
	f.Add(&gmailtest.Msg{ThrID: 11, Labels: []string{`\Inbox`}, Raw: mkMail(`Bob <bob@example.com>`, me, "", "Lunch?", "b2@example.com", "", "Noon at the usual place")})
	f.Add(&gmailtest.Msg{ThrID: 12, Raw: mkMail(`Example Shop <orders@shop.example.com>`, me, "", "Your order has shipped", "b3@shop.example.com", "",
		"Tracking number: 1Z999AA10123456784")})
	res, err := h.acc.Lookback(ctx, 180, 300)
	if err != nil {
		t.Fatal(err)
	}
	if res.Matched != 2 || res.Stored != 2 || res.Known != 0 {
		t.Fatalf("lookback: %+v", res)
	}
	if s := f.Searches(); len(s) != 1 || !strings.Contains(s[0], "X-GM-RAW") {
		t.Fatalf("searches: %v", s)
	}
	h.sink.mu.Lock()
	for id, n := range h.sink.notified {
		if n {
			t.Fatalf("the lookback is silent: %s", id)
		}
	}
	added := len(h.sink.added)
	h.sink.mu.Unlock()
	if added != 2 {
		t.Fatalf("added %d", added)
	}
	if conv := h.conv(10); conv.Title != "Your itinerary" {
		t.Fatalf("stored under its thread: %+v", conv)
	}
	again, err := h.acc.Lookback(ctx, 180, 300)
	if err != nil || again.Stored != 0 || again.Known != 2 {
		t.Fatalf("second lookback: %+v %v", again, err)
	}
	if got := GmailLookbackQuery(180); !strings.HasPrefix(got, `newer_than:180d ("itinerary" OR `) {
		t.Fatalf("query %q", got)
	}
}

// TestOutlookLookbackUsesPlainSearch: without X-GM-RAW, the lookback is SINCE and an OR of phrases.
func TestOutlookLookbackUsesPlainSearch(t *testing.T) {
	h := newOutlookHarness(t, "", nil)
	h.f.Add(&gmailtest.Msg{Labels: []string{`\Inbox`}, Raw: mkMail(`Example Shop <orders@shop.example.com>`, outlookMe, "", "Out for delivery today", "c1@shop.example.com", "",
		"Tracking number: 1Z999AA10123456784")})
	h.f.Add(&gmailtest.Msg{Labels: []string{`\Inbox`}, Raw: mkMail(`Bob <bob@example.com>`, outlookMe, "", "Lunch?", "c2@example.com", "", "Noon")})
	res, err := h.acc.Lookback(context.Background(), 180, 300)
	if err != nil {
		t.Fatal(err)
	}
	if res.Matched != 1 || res.Stored != 1 {
		t.Fatalf("lookback: %+v", res)
	}
	if s := h.f.Searches(); len(s) != 1 || strings.Contains(s[0], "X-GM-RAW") || !strings.Contains(s[0], "SINCE") {
		t.Fatalf("searches: %v", s)
	}
}

// cancelOnAdd ends the caller's context as soon as one message is stored.
type cancelOnAdd struct {
	*testSink
	cancel context.CancelFunc
}

func (s cancelOnAdd) ItemAdded(ctx context.Context, it *store.Item, notify bool) {
	s.testSink.ItemAdded(ctx, it, notify)
	s.cancel()
}

// TestInterruptedLookbackFinishesTheThreadsItStored: a lookback cut short after storing a message
// still gives that message's thread its archive state, because the next lookback skips it as known.
func TestInterruptedLookbackFinishesTheThreadsItStored(t *testing.T) {
	h := newHarness(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.acc = New(Options{
		Address: me, Auth: AppPassword{Username: me, Password: appPass}, Store: h.st, Blobs: &memBlobs{},
		Sink: cancelOnAdd{h.sink, cancel}, Log: zerolog.Nop(), IMAPAddr: h.f.Addr(), Plain: true,
	})
	// Both matches were archived on Gmail: neither carries the Inbox label.
	h.f.Add(&gmailtest.Msg{ThrID: 20, Raw: mkMail(`Example Air <info@air.example.com>`, me, "", "Your itinerary", "d1@air.example.com", "",
		"Booking reference: QX7K2B")})
	h.f.Add(&gmailtest.Msg{ThrID: 21, Raw: mkMail(`Example Shop <orders@shop.example.com>`, me, "", "Your order has shipped", "d2@shop.example.com", "",
		"Tracking number: 1Z999AA10123456784")})
	if _, err := h.acc.Lookback(ctx, 180, 300); !errors.Is(err, context.Canceled) {
		t.Fatalf("the interrupted lookback returned %v", err)
	}
	h.sink.mu.Lock()
	added := len(h.sink.added)
	h.sink.mu.Unlock()
	if added != 1 {
		t.Fatalf("stored %d messages before the interruption, want 1", added)
	}
	if conv := h.conv(20); !conv.Archived {
		t.Fatal("the stored thread of an archived email stayed in the Inbox after the interruption")
	}
	again, err := h.acc.Lookback(context.Background(), 180, 300)
	if err != nil || again.Known != 1 || again.Stored != 1 {
		t.Fatalf("the resumed lookback: %+v %v", again, err)
	}
	if conv := h.conv(21); !conv.Archived {
		t.Fatal("the resumed lookback left its thread unfinished")
	}
}
