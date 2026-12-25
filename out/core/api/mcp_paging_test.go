package api

import (
	"context"
	"slices"
	"testing"
	"time"

	"most/core/store"
	tb "most/core/toolbroker"
)

// mcpPagingBodies reads every page of a list tool and returns the record bodies in order.
func mcpPagingBodies(t *testing.T, f *mcpFixture, p tb.Principal, tool string, args map[string]any) []string {
	t.Helper()
	var bodies []string
	for page := 0; ; page++ {
		if page > 20 {
			t.Fatalf("%s never stopped paging", tool)
		}
		r := f.call(t, p, tool, args)
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		for _, rec := range r.Records {
			bodies = append(bodies, rec.Body)
		}
		if r.NextCursor == "" {
			return bodies
		}
		args["cursor"] = r.NextCursor
	}
}

func TestMCPListMessagesPagesPastHiddenItems(t *testing.T) {
	f := newMCPFixture(t)
	ctx := context.Background()
	conv, _, err := f.s.EnsureConversation(ctx, "!bob:mux.local", "signal:me", "dm")
	if err != nil {
		t.Fatal(err)
	}
	// Newest first: a message, two calls the tool never lists, then two older messages. The
	// second read is a short batch that still holds more than the page takes.
	for i, row := range []struct{ kind, text string }{
		{"message", "second"}, {"message", "third"},
		{"call", "missed call"}, {"call", "voice call"}, {"message", "newest"},
	} {
		item := &store.Item{AccountID: "signal:me", ConversationID: conv, Kind: row.kind, NativeID: "$paging" + itoa(i),
			SenderName: "Bob", TS: int64(3000 + i), Summary: row.text}
		if _, err := f.s.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
	}
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: allRead})
	got := mcpPagingBodies(t, f, p, "mux.list_messages",
		map[string]any{"profile_id": store.GlobalProfile, "chat_id": idStr(conv), "limit": 2})
	if want := []string{"newest", "third", "second"}; !slices.Equal(got, want) {
		t.Fatalf("paged messages = %q, want %q", got, want)
	}
}

func TestMCPListStoriesPagesThroughAShortBatch(t *testing.T) {
	f := newMCPFixture(t)
	ctx := context.Background()
	feed, _, err := f.s.EnsureConversation(ctx, "!paging-stories:mux.local", "signal:me", store.KindStoryFeed)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	want := []string{"story 4", "story 3", "story 2", "story 1", "story 0"}
	for i := range len(want) {
		item := &store.Item{AccountID: "signal:me", ConversationID: feed, Kind: store.KindStory, NativeID: "$story" + itoa(i),
			SenderName: "Alice", TS: now.Add(time.Duration(i-10) * time.Minute).UnixMilli(), Summary: "story " + itoa(i)}
		if _, err := f.s.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
	}
	call(t, f.c, "account.set_prefs", map[string]any{"account_id": "signal:me", "stories_enabled": true})
	p := f.open(t, tb.Grant{Profiles: []string{store.GlobalProfile}, AllAccounts: true, Scopes: []tb.Scope{tb.ScopeStories}})
	got := mcpPagingBodies(t, f, p, "mux.list_stories", map[string]any{"profile_id": store.GlobalProfile, "limit": 2})
	if !slices.Equal(got, want) {
		t.Fatalf("paged stories = %q, want %q", got, want)
	}
}
