package graph

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestMessengerStoryViewerScopesLoadAndKeepsHydratedMedia(t *testing.T) {
	f := newFixture(t)
	person := f.person("Alice", "engaged", "messenger/10001")
	f.on()
	const account = "messenger:20001"
	stub := ProviderStory{Author: "10001", Identity: "10001", Reel: "fixture-bucket", Media: "fixture-story", Story: Story{
		Key: "fb:fixture", Network: "messenger", Kind: "text", Stub: true,
		TS: f.now.Add(-time.Hour).UnixMilli(), Expire: f.now.Add(time.Hour).UnixMilli(),
	}}
	save := func(item ProviderStory) {
		t.Helper()
		if err := f.g.SaveMessengerStories(f.ctx, account, []ProviderStory{item}); err != nil {
			t.Fatal(err)
		}
	}
	save(stub)

	if _, _, err := f.g.MessengerStoryForLoad(f.ctx, person, stub.Key, map[string]bool{"messenger:20002": true}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("wrong account resolved story: %v", err)
	}
	scope := map[string]bool{account: true}
	if id, target, err := f.g.MessengerStoryForLoad(f.ctx, person, stub.Key, scope); err != nil || id != account || target.Media != stub.Media {
		t.Fatalf("story load unavailable: %v", err)
	}
	hydrated := stub
	hydrated.Stub, hydrated.Kind, hydrated.BlobRef = false, "image", "fixture-blob"
	save(hydrated)
	save(stub)
	items, err := f.g.PersonStoriesInAccounts(f.ctx, person, scope)
	if err != nil || len(items) != 1 || items[0].BlobRef != hydrated.BlobRef || !items[0].CanMarkSeen {
		t.Fatalf("story not retained locally: %+v, %v", items, err)
	}
	target, err := f.g.SeenTargetInAccounts(f.ctx, stub.Key, scope)
	if err != nil || target.MessengerBucketID != stub.Reel || target.MessengerStoryID != stub.Media {
		t.Fatalf("exact seen target missing: %+v, %v", target, err)
	}
	if _, err := f.g.SeenTargetInAccounts(f.ctx, stub.Key, map[string]bool{"messenger:20002": true}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("wrong account resolved seen target: %v", err)
	}
	for _, want := range []bool{true, false} {
		if got, err := f.g.ClaimStoryReceipt(f.ctx, stub.Key, target); err != nil || got != want {
			t.Fatalf("claim=%v, want %v, err=%v", got, want, err)
		}
	}
	if err := f.g.SetSourceOn(f.ctx, SourceMessengerStories, false); err != nil {
		t.Fatal(err)
	}
	items, err = f.g.PersonStoriesInAccounts(f.ctx, person, scope)
	if err != nil || len(items) != 0 {
		t.Fatalf("disabled source still visible: %+v, %v", items, err)
	}
}
