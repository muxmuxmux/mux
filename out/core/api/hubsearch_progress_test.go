package api

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"most/core/people"
	"most/core/store"
)

type hubProgressEvent struct {
	Type     string          `json:"type"`
	SearchID string          `json:"search_id"`
	Results  []*RankedResult `json:"results"`
}

func TestHubContactNamePreviewWhileIdentityDetailsArePending(t *testing.T) {
	c, _ := newBareCore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	contact, _ := savedHubSearchFixture(t, c, "whatsapp", "Quartz Contact", "saved")
	other, _ := savedHubSearchFixture(t, c, "telegram", "Quartz Outside", "outside")
	hidden, _ := savedHubSearchFixture(t, c, "whatsapp", "Quartz Hidden", "hidden")
	netPerson(t, c, "whatsapp", "Quartz Unsaved", "unsaved", "Synthetic note")
	if err := c.Store.MarkPerson(ctx, hidden, store.MarkHidden); err != nil {
		t.Fatal(err)
	}
	profile, err := c.Store.CreateProfile(ctx, "Work fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.SetAccountMember(ctx, profile.ID, "whatsapp:1", true); err != nil {
		t.Fatal(err)
	}
	alias, _, err := c.Store.EnsureIdentity(ctx, "kdeconnect", "fixture-nearby", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Store.DB.ExecContext(ctx, `INSERT INTO most_person_identity(person_id, identity_id, source) VALUES (?, ?, 'manual')`, contact, alias); err != nil {
		t.Fatal(err)
	}
	reading, resume := make(chan struct{}), make(chan struct{})
	enter := sync.OnceFunc(func() { close(reading) })
	c.peopleReads.NearbyAlias = func(_ context.Context, id int64, _ people.Ref, _ string) (string, bool, error) {
		if id == alias {
			enter()
			select {
			case <-resume:
			case <-ctx.Done():
				return "", false, ctx.Err()
			}
		}
		return "", false, nil
	}
	done := make(chan error, 1)
	go func() {
		_, err := c.searchQuery(searchQueryParams{Scope: "hub", Query: "quartz", ProfileID: profile.ID, OmitLegacyMessages: true})
		done <- err
	}()
	defer func() {
		close(resume)
		if err := <-done; err != nil {
			t.Errorf("ranked contact search: %v", err)
		}
	}()
	select {
	case <-reading:
	case <-ctx.Done():
		t.Fatal("the ranked search did not enter the identity projection")
	}
	for _, fixture := range []struct {
		profile string
		rail    *store.HubFilter
		want    []int64
	}{
		{want: []int64{contact, other}},
		{profile: profile.ID, want: []int64{contact}},
		{rail: &store.HubFilter{AccountIDs: []string{"whatsapp:1"}}, want: []int64{contact}},
		{profile: profile.ID, rail: &store.HubFilter{AccountIDs: []string{"telegram:1"}}},
	} {
		var rows []*RankedResult
		started := time.Now()
		if err := json.Unmarshal(call(t, c, "search.contacts_preview", map[string]any{
			"query": "quar", "profile_id": fixture.profile, "rail": fixture.rail,
		}), &rows); err != nil {
			t.Fatal(err)
		}
		t.Logf("listed %d saved contacts in %s while the ranked lookup was pending", len(rows), time.Since(started))
		ids := personIDs(rows)
		slices.Sort(ids)
		if !slices.Equal(ids, fixture.want) {
			t.Fatalf("preview widened scope or lost a saved contact: got %v, want %v", ids, fixture.want)
		}
		for _, row := range rows {
			if !row.Person.SavedContactPreview || len(row.Person.Identities) != 0 || row.Person.DisplayName == "" {
				t.Fatalf("preview should contain just the saved person's local row: %+v", row.Person)
			}
		}
	}
}

func TestHubSearchProgressPrecedesThreadDecoration(t *testing.T) {
	c, _ := newBareCore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	_, included := netPerson(t, c, "whatsapp", "Alice Fixture", "alice", "quartz lunch")
	netPerson(t, c, "telegram", "Bob Fixture", "bob", "quartz lunch")
	contact, contactThread := savedHubSearchFixture(t, c, "whatsapp", "Quartz Contact", "saved")
	savedHubSearchFixture(t, c, "telegram", "Quartz Out of Scope", "outside")
	groupConversation(t, c, "fixture-room", "Quartz Club")
	const mailAccount = "imap:fixture"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: mailAccount, Network: "imap", Kind: "email"}); err != nil {
		t.Fatal(err)
	}
	mail, _, err := c.Store.EnsureConversation(ctx, "fixture-mail", mailAccount, "email_thread")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Store.InsertItem(ctx, &store.Item{AccountID: mailAccount, ConversationID: mail,
		NativeID: "fixture-note", Kind: "email", TS: time.Now().UnixMilli(), Summary: "Unrelated note"}, true); err != nil {
		t.Fatal(err)
	}
	profile, err := c.Store.CreateProfile(ctx, "Work fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range []string{"whatsapp:1", mailAccount} {
		if err = c.Store.SetAccountMember(ctx, profile.ID, account, true); err != nil {
			t.Fatal(err)
		}
	}

	// Hold the existing thread decoration callback on a real in-scope mail thread.
	// Leave the read pool free for the same scoped FTS lookup the final ranker uses.
	decorating, continueDecoration := make(chan struct{}, 1), make(chan struct{})
	resume := sync.OnceFunc(func() { close(continueDecoration) })
	c.reads.HeaderParticipants = func(_ context.Context, ids []int64, _ string, _ int) (map[int64][]store.AvatarMember, error) {
		if slices.Contains(ids, mail) {
			select {
			case decorating <- struct{}{}:
			default:
			}
			select {
			case <-continueDecoration:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return nil, nil
	}

	id := reservedSearchID(t, c)
	previews := make(chan []*RankedResult, 4)
	c.SetEventHandler(func(raw []byte) {
		var e hubProgressEvent
		if err := json.Unmarshal(raw, &e); err == nil && e.Type == "search.progress" && e.SearchID == id {
			previews <- e.Results
		}
	})
	defer c.SetEventHandler(nil)
	done := make(chan struct{})
	var final *SearchResponse
	var queryErr error
	go func() {
		defer close(done)
		final, queryErr = c.searchQuery(searchQueryParams{Scope: "hub", Query: "quartz", ProfileID: profile.ID,
			SearchID: id, Live: true, Progressive: true, OmitLegacyMessages: true})
	}()
	defer func() {
		resume()
		c.cancelSearch(id)
		<-done
	}()
	select {
	case <-decorating:
	case <-done:
		t.Fatalf("query finished without reaching the decoration barrier: %v", queryErr)
	case <-ctx.Done():
		t.Fatal("thread decoration did not start")
	}
	var itemID int64
	var contactFound bool
	for itemID == 0 || !contactFound {
		select {
		case rows := <-previews:
			if len(rows) != 1 {
				t.Fatalf("preview should contain one scoped result: %+v", rows)
			}
			row := rows[0]
			if row.Message != nil && row.Message.Item != nil && row.Message.Item.ConversationID == included {
				itemID = row.Message.Item.ID
			} else if row.Person != nil && row.Person.ID == contact && row.PersonThread != nil && row.PersonThread.ConversationID == contactThread {
				contactFound = true
			} else {
				t.Fatalf("preview lost its exact profile match or route: %+v", row)
			}
		case <-ctx.Done():
			t.Fatal("message or saved contact waited for unrelated title decoration")
		}
	}
	select {
	case <-done:
		t.Fatal("final response arrived before the title projection completed")
	default:
	}
	resume()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("search did not finish after releasing thread decoration")
	}
	if queryErr != nil || final == nil || final.SearchID != id || len(final.Live) != 0 {
		t.Fatalf("completed search: %+v, %v", final, queryErr)
	}
	var messages, chats, contacts int
	for _, result := range final.Results {
		if result.Chat != nil && result.Chat.Title == "Quartz Club" {
			chats++
		}
		if result.Message != nil {
			messages++
			if result.Message.Item == nil || result.Message.Item.ID != itemID {
				t.Fatal("final response changed or widened the message candidate")
			}
		}
		if result.Person != nil {
			if result.Person.ID != contact {
				t.Fatal("final result widened the search profile")
			}
			contacts++
		}
	}
	if messages != 1 || chats != 1 || contacts != 1 || final.Results[0].Person == nil {
		t.Fatalf("final response should contain one match per kind, with the saved contact first: %s", describe(final.Results))
	}
}

func savedHubSearchFixture(t *testing.T, c *Core, network, name, native string) (int64, int64) {
	t.Helper()
	person, thread := netPerson(t, c, network, name, native, "synthetic note")
	identity, _, err := c.Store.EnsureIdentity(t.Context(), network, native, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Store.AddIdentitySource(t.Context(), identity, network+":1", store.OriginDirectory, "contact", 1); err != nil {
		t.Fatal(err)
	}
	return person, thread
}

func TestHubSearchContactsPrecedePendingMessages(t *testing.T) {
	c, _ := newBareCore(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	contact, conversation := savedHubSearchFixture(t, c, "whatsapp", "Quartz Contact", "saved")
	page := &hubSearchMessagePage{done: make(chan struct{})}
	finishPage := sync.OnceFunc(func() { close(page.done) })
	previews := make(chan []*RankedResult, 1)
	completed := make(chan error, 1)
	go func() {
		_, err := c.hubSearch(ctx, hubSearchIn{query: "quartz", messagePage: page, progress: func(results []*RankedResult) {
			previews <- results
		}})
		completed <- err
	}()
	defer finishPage()
	select {
	case rows := <-previews:
		if len(rows) != 1 || rows[0].Person == nil || rows[0].Person.ID != contact || rows[0].Message != nil {
			t.Fatalf("expected saved contact while the message lookup was blocked: %+v", rows)
		}
	case err := <-completed:
		t.Fatalf("ranker returned without waiting for the message lookup: %v", err)
	case <-ctx.Done():
		t.Fatal("contact progress waited for the message lookup")
	}
	messageHits, err := c.reads.SearchItems(ctx, store.ItemSearch{Query: "synthetic", Best: 2})
	if err != nil || len(messageHits) != 1 || messageHits[0].ConversationID != conversation {
		t.Fatalf("missing synthetic message: %+v, %v", messageHits, err)
	}
	page.hits = messageHits
	finishPage()
	select {
	case err = <-completed:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("ranker did not finish after the message lookup")
	}
}

func TestHubSearchProgressKeepsExactRail(t *testing.T) {
	c, _ := newBareCore(t)
	_, included := netPerson(t, c, "telegram", "Alice Fixture", "alice", "quartz lunch")
	netPerson(t, c, "whatsapp", "Bob Fixture", "bob", "quartz lunch")
	id := reservedSearchID(t, c)
	previews := make(chan []*RankedResult, 4)
	c.SetEventHandler(func(raw []byte) {
		var e hubProgressEvent
		if err := json.Unmarshal(raw, &e); err == nil && e.Type == "search.progress" && e.SearchID == id {
			previews <- e.Results
		}
	})
	defer c.SetEventHandler(nil)
	var response SearchResponse
	if err := json.Unmarshal(call(t, c, "search.query", map[string]any{
		"scope": "hub", "query": "quartz", "search_id": id, "live": true, "progressive": true,
		"omit_legacy_messages": true, "rail": map[string]any{"account_ids": []string{"telegram:1"}},
	}), &response); err != nil {
		t.Fatal(err)
	}
	check := func(rows []*RankedResult) {
		t.Helper()
		if len(rows) != 1 || rows[0].Message == nil || rows[0].Message.Item == nil || rows[0].Message.Item.ConversationID != included {
			t.Fatalf("rail search widened or lost the only matching message: %+v", rows)
		}
	}
	select {
	case rows := <-previews:
		check(rows)
	default:
		t.Fatal("scoped search returned without a local progress batch")
	}
	check(response.Results)
}
