package api

import (
	"errors"
	"testing"

	"most/core/store"
)

func TestPersonHistoryRequiresCurrentProfileAndPersonChat(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	account := &store.Account{ID: "matrix:fixture", Network: "matrix", LoginID: "fixture", State: "CONNECTED"}
	if err := c.Store.UpsertAccount(ctx, account); err != nil {
		t.Fatal(err)
	}
	id, _, err := c.Store.EnsureConversation(ctx, "fixture-dm", account.ID, "dm")
	if err != nil {
		t.Fatal(err)
	}
	personID := int64(17)
	if _, err = c.Store.DB.ExecContext(ctx, "INSERT INTO most_person(id,display_name) VALUES (17,'One'),(18,'Two')"); err != nil {
		t.Fatal(err)
	}
	if err = c.Store.SetConversationThread(ctx, id, "person", &personID); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Store.InsertItem(ctx, &store.Item{Kind: "message", AccountID: account.ID, ConversationID: id, NativeID: "fixture-item", TS: 1}, false); err != nil {
		t.Fatal(err)
	}
	conv, err := c.Store.GetConversation(ctx, id)
	if err != nil || conv == nil {
		t.Fatalf("fixture conversation: %v", err)
	}
	request := personHistoryRequest{PersonID: personID, ProfileID: store.GlobalProfile}
	if !c.personHistoryChatAllowed(ctx, request, conv) {
		t.Fatal("the existing one-to-one chat with a saved anchor should be eligible")
	}
	if err = c.saveHistory("account:"+account.ID, accountHistoryState{Mode: "off"}); err != nil {
		t.Fatal(err)
	}
	if c.personHistoryChatAllowed(ctx, request, conv) {
		t.Fatal("account history Off must be respected")
	}
	if err = c.saveHistory("account:"+account.ID, accountHistoryState{Mode: "on_demand"}); err != nil {
		t.Fatal(err)
	}
	other := personID + 1
	if err = c.Store.SetConversationThread(ctx, id, "person", &other); err != nil {
		t.Fatal(err)
	}
	if c.personHistoryChatAllowed(ctx, request, conv) {
		t.Fatal("a regrouped conversation must no longer be fetched for the former person")
	}
	request.PersonID = other
	request.ProfileID = store.EverythingProfile
	if c.personHistoryChatAllowed(ctx, request, conv) {
		t.Fatal("a supplied profile cannot widen the active profile")
	}
	c.mu.Lock()
	c.settings.Incognito = true
	c.mu.Unlock()
	request.ProfileID = store.GlobalProfile
	if c.personHistoryChatAllowed(ctx, request, conv) {
		t.Fatal("Incognito must withhold provider history")
	}
}

func TestPersonHistoryCoverageKeepsTwoExactSourceFrontiers(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	p := personHistoryRequest{PersonID: 71, ProfileID: store.GlobalProfile, Mode: "initial"}
	a := &store.Account{ID: "matrix:fixture", Network: "matrix", CreatedTS: 1, LoginID: "fixture"}
	b := &store.Account{ID: "email:fixture", Network: "email", CreatedTS: 2}
	boundaryA := store.PersonHistoryBoundary{TS: 100, ID: 10}
	boundaryB := store.PersonHistoryBoundary{}
	scopeAllowed := true
	counts := map[string]int{}
	finishA := false
	check := func() personHistoryResult {
		var result personHistoryResult
		c.checkPersonHistoryRoute(ctx, p, a.ID, personHistoryKey(p, a, []string{"chat", "room"}), boundaryA, false,
			func() bool { return scopeAllowed }, &result, func() (bool, error) {
				counts[a.ID]++
				return finishA, nil
			})
		c.checkPersonHistoryRoute(ctx, p, b.ID, personHistoryKey(p, b, []string{"mail", "fixture@example.test"}), boundaryB, true,
			func() bool { return scopeAllowed }, &result, func() (bool, error) {
				counts[b.ID]++
				return counts[b.ID] > 1, nil
			})
		return result
	}
	if result := check(); !result.Supported || !result.More || counts[a.ID] != 0 || counts[b.ID] != 1 {
		t.Fatalf("initial coverage = %+v, calls = %v", result, counts)
	}
	check()
	if counts[b.ID] != 1 {
		t.Fatal("reopen repeated a zero-match provider page")
	}
	p.Mode, p.BeforeTS, p.BeforeID = "earlier", 100, 11
	if result := check(); !result.More || result.MoreMail || counts[a.ID] != 0 || counts[b.ID] != 2 {
		t.Fatalf("route not yet reached and mail exhaustion = %+v, calls = %v", result, counts)
	}
	p.BeforeID, finishA = 10, true
	scopeAllowed = false
	if result := check(); result.Supported || counts[a.ID] != 0 {
		t.Fatalf("revoked route pulled a page: %+v, calls = %v", result, counts)
	}
	scopeAllowed = true
	if result := check(); result.More || counts[a.ID] != 1 || counts[b.ID] != 2 {
		t.Fatalf("exact frontier page = %+v, calls = %v", result, counts)
	}
	if result := check(); result.More || counts[a.ID] != 1 || counts[b.ID] != 2 {
		t.Fatalf("exhausted source was rechecked: %+v, calls = %v", result, counts)
	}
}

func TestPersonHistoryFailedPageRetriesOnlyExplicitly(t *testing.T) {
	c, _ := newBareCore(t)
	p := personHistoryRequest{PersonID: 71, ProfileID: store.GlobalProfile, Mode: "initial"}
	account := &store.Account{ID: "email:fixture", Network: "email", CreatedTS: 1}
	key := personHistoryKey(p, account, []string{"mail", "fixture@example.test"})
	calls := 0
	check := func() personHistoryResult {
		var result personHistoryResult
		c.checkPersonHistoryRoute(c.ctx, p, account.ID, key, store.PersonHistoryBoundary{}, true,
			func() bool { return true }, &result, func() (bool, error) {
				calls++
				if calls == 1 {
					return false, errors.New("fixture failure")
				}
				return true, nil
			})
		return result
	}
	if result := check(); result.Failures != 1 || !result.More {
		t.Fatalf("failure = %+v", result)
	}
	check()
	p.Mode, p.Empty = "earlier", true
	check()
	if calls != 1 {
		t.Fatalf("automatic retry count = %d", calls)
	}
	p.Mode = "retry"
	if result := check(); result.Failures != 0 || result.More || calls != 2 {
		t.Fatalf("explicit retry = %+v, calls = %d", result, calls)
	}
}
