package api

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
	"time"

	"most/core/store"
)

func TestPersonMultiSteamClaimsOneExactAttemptAndBindsItsAcknowledgement(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	ready := make(chan struct{}, 1)
	c, err := New(Config{DataDir: t.TempDir(), Networks: []string{"none"}, SteamAndroid: true,
		SecretsKey: base64.StdEncoding.EncodeToString(make([]byte, 32)),
		OnEvent: func(raw []byte) {
			var evt struct{ Type string }
			if json.Unmarshal(raw, &evt) == nil && evt.Type == "core.ready" {
				ready <- struct{}{}
			}
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	select {
	case <-ready:
	case <-time.After(30 * time.Second):
		t.Fatal("core did not become ready")
	}
	ctx := t.Context()
	const account = "steam/76561197960265770"
	const peer = "76561197960265771"
	const other = "76561197960265772"
	call(t, c, "steam.register", map[string]any{"id": account,
		"account": steamCredentials{AccountName: "fixture-owner", Token: "synthetic-token"}})
	call(t, c, "steam.roster", map[string]any{"id": account, "friends": []steamRosterFriend{{ID: peer, Name: "Example friend"}}})
	ingest := func(message steamMessage) *store.Item {
		t.Helper()
		var items []*store.Item
		if err := json.Unmarshal(call(t, c, "steam.ingest", map[string]any{"id": account, "messages": []steamMessage{message}}), &items); err != nil ||
			len(items) != 1 || items[0] == nil {
			t.Fatalf("Steam fixture lost source item: %v", err)
		}
		return items[0]
	}
	item := ingest(steamMessage{Peer: peer, Timestamp: 1700000000, Ordinal: 1, Text: "Fixture incoming", Backfill: true})
	if _, err := c.people.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	conv, err := c.Store.GetConversation(ctx, item.ConversationID)
	if err != nil || conv == nil || conv.ThreadPersonID == nil {
		t.Fatalf("Steam fixture needs an exact merged conversation: %v", err)
	}
	profile, err := c.Store.CreateProfile(ctx, "Fixture profile", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetAccountMember(ctx, profile.ID, account, true); err != nil {
		t.Fatal(err)
	}
	owner := store.PersonMultiSendOwner{PersonID: *conv.ThreadPersonID, ProfileID: profile.ID}
	lanes, routes, err := c.personMultiPayloadRoutes(personMultiSendParams{PersonID: owner.PersonID, ProfileID: owner.ProfileID})
	if err != nil || len(routes) != 1 || routes[0].AccountID != account || routes[0].ConversationID != conv.ID || routes[0].Media != nil {
		t.Fatalf("expected one exact text-only Steam route: %+v, %v", routes, err)
	}
	draft := lanes[routes[0].RouteID]
	draft.Text = "Fictional shared text"

	enqueue := func(reviewID string) *store.BroadcastRecipient {
		t.Helper()
		id, err := c.Store.CreatePersonMultiSend(ctx, owner, reviewID, draft.Text, []*store.BroadcastRecipient{draft})
		if err != nil {
			t.Fatal(err)
		}
		dispatch, err := c.Store.GetBroadcast(ctx, id)
		if err != nil || dispatch == nil || len(dispatch.Recipients) != 1 {
			t.Fatalf("fixture has no stored send lane: %v", err)
		}
		lane := dispatch.Recipients[0]
		claimed, err := c.Store.MarkRecipientSending(ctx, lane.ID)
		if err != nil || !claimed {
			t.Fatalf("the reviewed lane was not marked sending: %v", err)
		}
		if err := (*broadcastSender)(c).SendReviewed(ctx, conv, lane); err != nil {
			t.Fatal(err)
		}
		if err := c.Store.FinishSavedRecipient(ctx, lane.ID, nil); err != nil {
			t.Fatal(err)
		}
		return lane
	}
	claim := func() *steamPersonMultiClaim {
		t.Helper()
		var claimed *steamPersonMultiClaim
		if err := json.Unmarshal(call(t, c, "steam.person_multi_claim", map[string]string{"id": account}), &claimed); err != nil {
			t.Fatal(err)
		}
		return claimed
	}

	lane := enqueue("fixture-echo-first")
	if wrong, err := c.claimSteamPersonMultiSend("steam/76561197960265773"); err != nil || wrong != nil {
		t.Fatalf("another account could claim the reviewed send: %v", err)
	}
	attempt := claim()
	if attempt == nil || attempt.Peer != peer || attempt.Text != draft.Text || attempt.ClientID == "" {
		t.Fatal("wrong Steam claim")
	}
	if again := claim(); again != nil {
		t.Fatal("the dispatched Steam attempt was claimed again")
	}
	ordinal := uint32(2)
	ack := steamPersonMultiCompletion{Attempt: attempt.Attempt, Peer: other, Outcome: "sent", Timestamp: 1700000001, Ordinal: &ordinal}
	if err := c.completeSteamPersonMultiSend(account, ack); err == nil {
		t.Fatal("a Steam acknowledgement for a different friend was accepted")
	}
	echo := ingest(steamMessage{Peer: peer, Timestamp: ack.Timestamp, Ordinal: ordinal, Text: draft.Text, Outgoing: true})
	ack.Peer = peer
	for i := 0; i < 2; i++ {
		if err := c.completeSteamPersonMultiSend(account, ack); err != nil {
			t.Fatal(err)
		}
	}
	dispatch, err := c.Store.GetPersonMultiSend(ctx, store.PersonMultiSendOwner{
		ID: lane.BroadcastID, PersonID: owner.PersonID, ProfileID: owner.ProfileID,
	}, store.TimelineQuery{})
	if err != nil || dispatch == nil || len(dispatch.Routes) != 1 || dispatch.Routes[0].ItemStatus != "sent" ||
		len(dispatch.Routes[0].SourceItemIDs) != 1 || dispatch.Routes[0].SourceItemIDs[0] != echo.ID {
		t.Fatalf("the exact Steam live echo was not adopted as the only sent item: %v", err)
	}

	lane = enqueue("fixture-claim-interrupted")
	attempt = claim()
	if attempt == nil {
		t.Fatal("expected one second pending route")
	}
	if err := c.Store.RecoverInterruptedSteamPersonMultiSends(ctx); err != nil {
		t.Fatal(err)
	}
	if again := claim(); again != nil {
		t.Fatal("an interrupted Steam claim was replayed")
	}
	if err := c.Store.RetryPersonMultiSendRecipient(ctx, lane.BroadcastID, lane.ID, 0); err == nil {
		t.Fatal("an uncertain Steam claim became retryable")
	}

	c.steamPresence.Delete(account)
	if _, routes, err := c.personMultiPayloadRoutes(personMultiSendParams{PersonID: owner.PersonID, ProfileID: owner.ProfileID}); err != nil || len(routes) != 0 {
		t.Fatalf("Steam picker exposed a route before its current roster: %v", err)
	}
	call(t, c, "steam.roster", map[string]any{"id": account, "friends": []steamRosterFriend{{ID: peer, Name: "Example friend"}}})
	if err := c.Store.SetAccountMember(ctx, profile.ID, account, false); err != nil {
		t.Fatal(err)
	}
	if _, routes, err := c.personMultiPayloadRoutes(personMultiSendParams{PersonID: owner.PersonID, ProfileID: owner.ProfileID}); err != nil || len(routes) != 0 {
		t.Fatalf("Steam picker exposed a removed account grant: %v", err)
	}
}
