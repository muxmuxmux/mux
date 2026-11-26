package api

import (
	"encoding/json"
	"testing"

	"most/core/sources/gmail"
	"most/core/store"
)

func TestEmailDisplayUsesCachedPicturesAndOnlyOwnBCC(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	account := gmail.AccountID("alice@example.com")
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "email", Network: gmail.Network}); err != nil {
		t.Fatal(err)
	}
	conv, _, err := c.Store.EnsureConversation(ctx, "email-display", account, "email_thread")
	if err != nil {
		t.Fatal(err)
	}
	sender, _, err := c.Store.EnsureIdentity(ctx, gmail.Network, "bob@example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	image, err := c.blobs.Put([]byte("cached-image-fixture"))
	if err != nil {
		t.Fatal(err)
	}
	avatar := string(c.blobs.URI(image))
	if err := c.Store.SetIdentityAvatar(ctx, sender, avatar); err != nil {
		t.Fatal(err)
	}
	message, err := c.blobs.Put([]byte("From: Alice <alice@example.com>\r\nBcc: Carol <carol@example.com>\r\nSubject: Example\r\n\r\nHello\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	insert := func(native, blob string, own bool) int64 {
		t.Helper()
		p, _ := json.Marshal(gmail.Payload{Subject: "Example"})
		item := &store.Item{
			AccountID: account, ConversationID: conv, NativeID: native, Kind: "email", TS: 50,
			FromMe: own, SenderIdentityID: &sender, BlobRef: blob, Payload: p,
		}
		if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
		return item.ID
	}
	in := insert("received", message, false)
	from, err := c.emailDisplayFor(in)
	if err != nil || from.Avatar != avatar || len(from.BCC) != 0 {
		t.Fatalf("incoming display did not use the cached avatar or exposed BCC: %v", err)
	}
	outgoing := insert("sent", message, true)
	out, err := c.emailDisplayFor(outgoing)
	if err != nil || len(out.BCC) != 1 || out.BCC[0].Addr != "carol@example.com" || out.Avatar != "" {
		t.Fatalf("outgoing display did not use its own stored BCC: %v", err)
	}
	if err := c.Store.SetIdentityAvatar(ctx, sender, "https://example.com/picture.png"); err != nil {
		t.Fatal(err)
	}
	safe, err := c.emailDisplayFor(in)
	if err != nil || safe.Avatar != "" || len(safe.BCC) != 0 {
		t.Fatal("display accepted an uncached avatar")
	}
}
