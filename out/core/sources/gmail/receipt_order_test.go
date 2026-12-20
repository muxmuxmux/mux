package gmail

import (
	"strings"
	"testing"
	"time"

	"most/core/store"
)

func TestStoredGmailAppendOrderIsIndependentOfSenderDate(t *testing.T) {
	ctx := t.Context()
	st := openStore(t)
	const account = "gmail:fixture@example.com"
	if err := st.UpsertAccount(ctx, &store.Account{ID: account, Kind: "email", Network: Network}); err != nil {
		t.Fatal(err)
	}
	a := New(Options{AccountID: account, Address: "fixture@example.com", Store: st})
	const box = "[Gmail]/All Mail"
	const generation = 32
	writeMail := func(label, headerDate string, uid, validity uint32, observed time.Time) (*store.Item, *Payload) {
		t.Helper()
		id := label + "@example.com"
		m := &meta{uid: uid, mailbox: box, thrid: label, msgid: label, date: observed}
		body := mkMail("carrier@example.com", "fixture@example.com", "", "Fictional gate update", id, "", "Departure gate: D33")
		raw := []byte(strings.Replace(string(body), "Mon, 16 Nov 2026 10:00:00 +0000", headerDate, 1))
		chat, err := a.storeMessage(ctx, m, raw, false, true, validity)
		if err != nil {
			t.Fatal(err)
		}
		items, err := st.ListItems(ctx, chat, 0, 1)
		if err != nil || len(items) != 1 {
			t.Fatalf("expected one stored fixture message: %d %v", len(items), err)
		}
		payload, err := DecodePayload(items[0].Payload)
		if err != nil {
			t.Fatal(err)
		}
		return items[0], payload
	}
	observed := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	current, currentPayload := writeMail("known", "Mon, 16 Nov 2026 10:15:00 +0000", 20, generation, observed.Add(time.Hour))
	old, oldPayload := writeMail("earlier-receipt", "Mon, 16 Nov 2026 11:15:00 +0000", 19, generation, observed)
	if old.TS <= current.TS || oldPayload.AttachmentSource.AppendedAfter(currentPayload.AttachmentSource) ||
		!currentPayload.AttachmentSource.AppendedAfter(oldPayload.AttachmentSource) {
		t.Fatal("sender Date changed the server-assigned original mailbox order")
	}
	_, fresh := writeMail("fresh", "Mon, 16 Nov 2026 11:30:00 +0000", 21, generation, observed.Add(2*time.Hour))
	_, reset := writeMail("reset", "Mon, 16 Nov 2026 11:45:00 +0000", 22, generation+1, observed.Add(3*time.Hour))
	if !fresh.AttachmentSource.AppendedAfter(currentPayload.AttachmentSource) ||
		reset.AttachmentSource.AppendedAfter(currentPayload.AttachmentSource) {
		t.Fatal("mailbox generation was ignored or a newer append was missed")
	}
}
