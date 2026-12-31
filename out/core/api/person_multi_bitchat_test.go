package api

import (
	"strings"
	"testing"

	"most/core/sources/bitchat"
	"most/core/store"
)

func TestPersonMultiBitchatAcceptsOnlyOneWholeNativeText(t *testing.T) {
	exact := strings.Repeat("é", 127) + "x"
	if len(exact) != bitchat.MaxPrivateContent || personMultiBitchatTextError(exact) != nil {
		t.Fatal("the maximum complete UTF-8 text should fit one private message")
	}
	for _, text := range []string{exact + "x", strings.Repeat("é", 128), " ", string([]byte{0xff})} {
		if personMultiBitchatTextError(text) == nil {
			t.Fatal("accepted text that cannot be sent as one complete private message")
		}
	}
}

// The ordinary Bitchat core fixture supplies the same simulated two-device radio and receipt.
func checkPersonMultiBitchatAttempt(t *testing.T, c *Core, phone *phonePeer, conv *store.Conversation) {
	t.Helper()
	ctx := t.Context()
	personID := *conv.ThreadPersonID
	profile, err := c.Store.CreateProfile(ctx, "Fixture profile", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Store.SetAccountMember(ctx, profile.ID, conv.AccountID, true); err != nil {
		t.Fatal(err)
	}
	draft, _, err := c.personMultiBitchatLane(ctx, personID, conv)
	if err != nil || draft == nil {
		t.Fatalf("the exact private Bitchat route was not resolved: %v", err)
	}
	if wrong, _, err := c.personMultiBitchatLane(ctx, personID+1, conv); err != nil || wrong != nil {
		t.Fatal("another person can claim the exact Bitchat conversation")
	}
	text := "Fictional multi-send text"
	draft.ProfileID, draft.Text = profile.ID, text
	id, err := c.Store.CreatePersonMultiSend(ctx, store.PersonMultiSendOwner{PersonID: personID, ProfileID: profile.ID},
		"fixture-bitchat", text, []*store.BroadcastRecipient{draft})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := c.Store.GetBroadcast(ctx, id)
	if err != nil || batch == nil || len(batch.Recipients) != 1 {
		t.Fatalf("expected one frozen BitChat route: %v", err)
	}
	lane := batch.Recipients[0]
	if claimed, err := c.Store.MarkRecipientSending(ctx, lane.ID); err != nil || !claimed {
		t.Fatalf("the exact Bitchat lane could not be claimed: %v", err)
	}
	send := store.WithBlastRecipient(ctx, lane.ID)
	if err := c.sendPersonMultiBitchat(send, conv, lane, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Store.FinishSavedRecipient(ctx, lane.ID, nil); err != nil {
		t.Fatal(err)
	}
	var nativeID string
	waitUntil(t, func() bool {
		batch, err := c.Store.GetBroadcast(ctx, id)
		if err != nil || batch == nil || len(batch.Recipients) != 1 {
			return false
		}
		saved := batch.Recipients[0]
		nativeID = saved.ItemNativeID
		return nativeID != "" && saved.ItemStatus == "delivered" && phone.has(func() bool {
			return len(phone.private) == 2 && phone.private[1] == text
		})
	})
	if err := c.sendPersonMultiBitchat(send, conv, lane, nil); err == nil {
		t.Fatal("a repeat of the claimed lane created another native source")
	}
	if err := c.Store.SetAccountMember(ctx, profile.ID, conv.AccountID, false); err != nil {
		t.Fatal(err)
	}
	if allowed, err := c.personMultiBitchatPermit(conv.AccountID, nativeID)(); err != nil || allowed {
		t.Fatalf("the original attempt survived revocation: %v, %v", allowed, err)
	}
}
