package gmail

import (
	"context"
	"strings"
	"testing"

	"most/core/sources/gmail/gmailtest"
)

func lastSMTP(s *fakeSMTP, n int) smtpMsg {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.got[n-1]
}

func smtpCount(s *fakeSMTP) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.got)
}

func TestReplyToOneMessage(t *testing.T) {
	ctx := context.Background()
	s := newFakeSMTP(t)
	h := newHarness(t, s.addr)
	h.f.Add(&gmailtest.Msg{ThrID: 9, Labels: []string{`\Inbox`}, Raw: mkMail("nadja@example.com", me+", marta@example.com", "", "Trip", "t1@example.com", "", "Where to?")})
	h.f.Add(&gmailtest.Msg{ThrID: 9, Labels: []string{`\Inbox`}, Raw: mkMail("marta@example.com", me+", nadja@example.com", "", "Re: Trip", "t2@example.com", "t1@example.com", "Mountains")})
	h.run()
	h.waitSync()
	items := h.items(h.conv(9).ID)
	first := items[0]

	// Reply answers the chosen (older) message and only its sender.
	if _, err := h.acc.ReplyTo(ctx, first.ID, false, "Sea!"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "reply sent", func() bool { return smtpCount(s) == 1 })
	got := lastSMTP(s, 1)
	if strings.Join(got.to, ",") != "nadja@example.com" || !strings.Contains(got.data, "In-Reply-To: <t1@example.com>") || !strings.Contains(got.data, "References: <t1@example.com>") {
		t.Fatalf("reply: %v\n%s", got.to, got.data)
	}
	// Reply all adds everyone else on it except the user.
	if _, err := h.acc.ReplyTo(ctx, first.ID, true, "Sea, both of you!"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "reply all sent", func() bool { return smtpCount(s) == 2 })
	if got = lastSMTP(s, 2); strings.Join(got.to, ",") != "nadja@example.com,marta@example.com" {
		t.Fatalf("reply all: %v", got.to)
	}
	if n := len(h.items(h.conv(9).ID)); n != 4 {
		t.Fatalf("replies are not in the thread: %d items", n)
	}
}

func TestNewEmailJoinsItsGmailThread(t *testing.T) {
	ctx := context.Background()
	s := newFakeSMTP(t)
	h := newHarness(t, s.addr)
	h.run()
	h.waitSync()
	it, err := h.acc.SendNew(ctx, []Address{{Addr: "nadja@example.com"}}, nil, "Dinner on Friday?", "Are you free?")
	if err != nil {
		t.Fatal(err)
	}
	provisional := it.ConversationID
	if c, _ := h.st.GetConversation(ctx, provisional); c == nil || c.Kind != "email_thread" || c.Title != "Dinner on Friday?" {
		t.Fatalf("provisional conversation %+v", c)
	}
	waitFor(t, "sent", func() bool { return smtpCount(s) == 1 })
	got := lastSMTP(s, 1)
	if !strings.Contains(got.data, "Subject: Dinner on Friday?") || strings.Contains(got.data, "In-Reply-To") {
		t.Fatalf("new email:\n%s", got.data)
	}
	if _, err = h.acc.SendNew(ctx, []Address{{Addr: "not an address"}}, nil, "x", "y"); err == nil {
		t.Fatal("a bad address is accepted")
	}
	// Gmail files the sent copy in All Mail under its own thread: the item moves there.
	p, _ := DecodePayload(it.Payload)
	<-h.f.Idling
	h.f.Add(&gmailtest.Msg{ThrID: 555, Labels: []string{`\Sent`}, Flags: []string{`\Seen`}, Raw: mkMail(me, "nadja@example.com", "", "Dinner on Friday?", p.MessageID, "", "Are you free?")})
	waitFor(t, "moved into the Gmail thread", func() bool {
		cur, _ := h.st.ItemByNativeID(ctx, it.NativeID)
		return cur != nil && cur.ConversationID != provisional
	})
	waitFor(t, "provisional conversation removed", func() bool {
		c, _ := h.st.GetConversation(ctx, provisional)
		return c == nil
	})
	if c := h.conv(555); c.Title != "Dinner on Friday?" || len(h.items(c.ID)) != 1 {
		t.Fatalf("gmail thread %+v", c)
	}
}
