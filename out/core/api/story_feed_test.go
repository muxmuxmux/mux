package api

import (
	"encoding/json"
	"testing"

	"most/core/store"
)

func TestAccountStoriesOptIn(t *testing.T) {
	c, events := newBareCore(t)
	ctx := c.ctx
	const first, second, ordinary = "instagram:fixture-one", "instagram:fixture-two", "slack:fixture"
	for _, a := range []*store.Account{
		{ID: first, Network: "instagram", Kind: "chat"},
		{ID: second, Network: "instagram", Kind: "chat"},
		{ID: ordinary, Network: "slack", Kind: "chat"},
	} {
		if err := c.Store.UpsertAccount(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Store.SetMeta(ctx, accountPrefsKey(first), `{"label":"Fixture","muted":true}`); err != nil {
		t.Fatal(err)
	}
	var view []*AccountView
	if err := json.Unmarshal(call(t, c, "accounts.list", nil), &view); err != nil {
		t.Fatal(err)
	}
	for _, a := range view {
		switch a.ID {
		case first, second:
			if a.Prefs.StoriesEnabled || !a.CanUseStories {
				t.Fatalf("default-off Story account = %+v", a)
			}
		case ordinary:
			if a.CanUseStories {
				t.Fatal("ordinary status account unexpectedly offers the Stories switch")
			}
		}
	}
	if _, _, admitted := c.storyAccountContext(ctx, first); admitted {
		t.Fatal("request admitted before opting in")
	}
	toggle := func(account string, enabled bool) AccountView {
		t.Helper()
		var v AccountView
		reply := call(t, c, "account.set_prefs", map[string]any{"account_id": account, "stories_enabled": enabled})
		if err := json.Unmarshal(reply, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	prefs := toggle(first, true).Prefs
	if !prefs.StoriesEnabled || prefs.Label != "Fixture" || !prefs.Muted {
		t.Fatalf("toggle did not preserve saved preferences: %+v", prefs)
	}
	accounts, err := c.storyProfileAccounts(ctx, "")
	if err != nil || !accounts[first] || accounts[second] || !accounts[ordinary] {
		t.Fatalf("Story scope = %v, err=%v", accounts, err)
	}
	run, release, admitted := c.storyAccountContext(ctx, first)
	if !admitted {
		t.Fatal("request refused after opt-in")
	}
	defer release()
	if _, _, admitted := c.storyAccountContext(ctx, second); admitted {
		t.Fatal("opting in enabled another login of the same network")
	}
	toggle(second, true)
	other, releaseOther, admitted := c.storyAccountContext(ctx, second)
	if !admitted {
		t.Fatal("second account could not opt in")
	}
	defer releaseOther()
	toggle(first, false)
	if run.Err() == nil || other.Err() != nil {
		t.Fatal("disable did not cancel only the selected account's request")
	}
	toggle(first, true)
	if run.Err() == nil {
		t.Fatal("re-enabling revived a canceled request")
	}
	if next, releaseNext, admitted := c.storyAccountContext(ctx, first); !admitted || next.Err() != nil {
		t.Fatal("re-enabling did not restore admission")
	} else {
		releaseNext()
	}
	sawStory := false
	for _, event := range events() {
		sawStory = sawStory || event["type"] == "graph.stories.changed"
	}
	if !sawStory {
		t.Fatal("toggle did not notify the story viewer")
	}
}
