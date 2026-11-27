package store

import (
	"bytes"
	"context"
	"testing"
)

func TestPersonMultiPayloadPersistsAndHidesSubjectWithoutVisibleEmail(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	for _, a := range []*Account{
		{ID: "gmessages:fixture", Kind: "chat", Network: "gmessages"},
		{ID: "imap:fixture", Kind: "email", Network: "imap"},
	} {
		if err := s.UpsertAccount(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_person (id, display_name) VALUES (7, 'Fixture')`); err != nil {
		t.Fatal(err)
	}
	identity, _, err := s.EnsureIdentity(ctx, "androidcontacts", "device/fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (7, ?, 'auto')`, identity); err != nil {
		t.Fatal(err)
	}
	for _, key := range [][2]string{{"email", "recipient@example.com"}, {"phone", "+16135550101"}} {
		if err := s.AddIdentityKey(ctx, identity, key[0], key[1]); err != nil {
			t.Fatal(err)
		}
	}
	owner := PersonMultiSendOwner{PersonID: 7, ProfileID: EverythingProfile, Payload: &PersonMultiSendPayload{
		RequestHash: "fixture-hash", Subject: "Email subject", Attachment: &PersonMultiSendAttachment{
			Kind: "file", Mime: "application/pdf", Name: "fixture.pdf", Size: 4,
		}, Bytes: []byte("pdf!"),
	}}
	lanes := []*BroadcastRecipient{
		{AddressRoute: "phone:fixture", Network: "gmessages", FrozenAccountID: "gmessages:fixture", Name: "+16135550101", ProfileID: EverythingProfile},
		{AddressRoute: "email:fixture", Network: "imap", FrozenAccountID: "imap:fixture", Name: "recipient@example.com", EmailAddress: "recipient@example.com", ProfileID: EverythingProfile},
	}
	owner.ID, err = s.CreatePersonMultiSend(ctx, owner, "send:fixture", "Shared text", lanes)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := s.PersonMultiSendPayload(ctx, owner.ID, true)
	if err != nil || payload == nil || !bytes.Equal(payload.Bytes, []byte("pdf!")) {
		t.Fatalf("frozen body was not durably stored: %+v %v", payload, err)
	}
	all, err := s.ScopedPersonTimeline(ctx, owner.PersonID, owner.ProfileID, TimelineQuery{})
	if err != nil || len(all) != 1 || all[0].MultiSend == nil || all[0].MultiSend.Subject != "Email subject" ||
		all[0].MultiSend.Attachment == nil || len(all[0].MultiSend.Routes) != 2 {
		t.Fatalf("unbound payload: %+v %v", all, err)
	}
	filtered, err := s.GetPersonMultiSend(ctx, owner, TimelineQuery{Networks: []string{"gmessages"}})
	if err != nil || filtered == nil || filtered.Subject != "" || filtered.Text != "Shared text" ||
		len(filtered.Routes) != 1 || filtered.Routes[0].Email {
		t.Fatalf("phone-only view exposed the subject: %+v %v", filtered, err)
	}

	email, err := s.GetBroadcast(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	emailLane := email.Recipients[1]
	claimed, err := s.MarkRecipientSending(ctx, emailLane.ID)
	if err != nil || !claimed {
		t.Fatalf("claim: %t, %v", claimed, err)
	}
	conv, _, err := s.EnsureConversation(ctx, "fixture-email", "imap:fixture", "email_thread")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.BindPersonMultiSendConversation(ctx, conv, 7, "imap:fixture", "email_thread"); err != nil {
		t.Fatal(err)
	}
	item := &Item{Kind: "email", ConversationID: conv, AccountID: "imap:fixture", NativeID: "fixture-out", FromMe: true,
		TS: now(), SendStatus: "pending", Summary: "Shared text"}
	if _, err := s.InsertItem(WithBlastRecipient(ctx, emailLane.ID), item, false); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishSavedRecipient(ctx, emailLane.ID, nil); err != nil {
		t.Fatal(err)
	}
	bound, err := s.GetPersonMultiSend(ctx, owner, TimelineQuery{})
	if err != nil || bound == nil || len(bound.Routes) != 2 || bound.Routes[1].ConversationID != conv ||
		bound.Routes[1].RouteID != "email:fixture" || len(bound.Routes[1].SourceItemIDs) != 1 {
		t.Fatalf("binding changed the exact deferred route: %+v %v", bound, err)
	}
	phoneConv, _, err := s.EnsureConversation(ctx, "fixture-phone", "gmessages:fixture", "dm")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.BindPersonMultiSendConversation(ctx, phoneConv, 7, "gmessages:fixture", "dm"); err != nil {
		t.Fatal(err)
	}
	phoneLane := email.Recipients[0]
	claimed, err = s.MarkRecipientSending(ctx, phoneLane.ID)
	if err != nil || !claimed {
		t.Fatalf("phone claim: %t, %v", claimed, err)
	}
	phone := &Item{Kind: "message", ConversationID: phoneConv, AccountID: "gmessages:fixture", NativeID: "fixture-phone-item",
		FromMe: true, TS: now(), SendStatus: "pending", Summary: "Shared text"}
	if _, err := s.InsertItem(WithBlastRecipient(ctx, phoneLane.ID), phone, false); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishSavedRecipient(ctx, phoneLane.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetItemSendStatus(ctx, item.NativeID, "sent", ""); err != nil {
		t.Fatal(err)
	}
	stillNeeded, err := s.PersonMultiSendPayload(ctx, owner.ID, true)
	if err != nil || stillNeeded == nil || len(stillNeeded.Bytes) != 4 {
		t.Fatalf("bytes were released while a route was pending: %+v %v", stillNeeded, err)
	}
	if _, err := s.SetItemSendStatus(ctx, phone.NativeID, "sent", ""); err != nil {
		t.Fatal(err)
	}
	released, err := s.PersonMultiSendPayload(ctx, owner.ID, true)
	if err != nil || released == nil || len(released.Bytes) != 0 || released.Attachment == nil {
		t.Fatalf("last acknowledgement did not release the queued copy: %+v %v", released, err)
	}

	if err := s.DeleteItemForMe(ctx, item.NativeID); err != nil {
		t.Fatal(err)
	}
	after, err := s.GetPersonMultiSend(ctx, owner, TimelineQuery{})
	if err != nil || after == nil || after.Subject != "" || len(after.Routes) != 1 {
		t.Fatalf("deleted email leaked subject: %+v %v", after, err)
	}
}
