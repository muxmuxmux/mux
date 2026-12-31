package api

import (
	"testing"

	"most/core/store"
)

func TestLocationEndpointsRequireTheSelectedAccountAndProfile(t *testing.T) {
	c, _ := newBareCore(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const account = "telegram:100"
	must(c.Store.UpsertAccount(c.ctx, &store.Account{ID: account, Kind: "chat", Network: "telegram", BridgeID: "telegram", LoginID: "100"}))
	conv, _, err := c.Store.EnsureConversation(c.ctx, "!fixture-location:most.local", account, "dm")
	must(err)
	profile, err := c.Store.CreateProfile(c.ctx, "Fixture work", "", "")
	must(err)

	for _, method := range []string{"channel.send_location", "live.start"} {
		t.Run(method, func(t *testing.T) {
			params := map[string]any{
				"conversation_id": conv, "account_id": "telegram:200", "profile_id": store.EverythingProfile,
				"lat": 45, "lng": -75, "duration_s": 900,
			}
			if got := callErr(c, method, params); got != "The selected chat is unavailable for sharing a location" {
				t.Fatalf("wrong account: %q", got)
			}
			params["account_id"], params["profile_id"] = account, profile.ID
			if got := callErr(c, method, params); got != "this conversation is outside the active profile" {
				t.Fatalf("outside profile: %q", got)
			}
		})
	}
	must(c.Store.SetAccountMember(c.ctx, profile.ID, account, true))
	selected, err := c.locationDestination(conv, profile.ID, account)
	if err != nil || selected == nil || selected.ID != conv {
		t.Fatalf("eligible destination: %v %v", selected, err)
	}
}
