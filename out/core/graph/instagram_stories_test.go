package graph

import (
	"strings"
	"testing"
	"time"
)

func TestInstagramStoryViewerUsesExactReceivingAccount(t *testing.T) {
	f := newFixture(t)
	person := f.person("Alice", "engaged", "instagram/4101")
	f.on()
	const account = "instagram:3001"
	story := InstagramStory{Author: "4101", Identity: "4101", Reel: "4101", Media: "5101", Story: Story{
		Key: "ig:instagram:3001:4101:4101:5101", Network: "instagram", Kind: "image",
		TS: f.now.Add(-time.Hour).UnixMilli(), Expire: f.now.Add(time.Hour).UnixMilli(),
		Viewed: true, BlobRef: "fictional-blob", Mime: "image/jpeg",
	}}
	if err := f.g.SaveInstagramStories(f.ctx, account, []InstagramStory{story}, true); err != nil {
		t.Fatal(err)
	}
	stub := story
	stub.Stub, stub.BlobRef = true, ""
	if err := f.g.SaveInstagramStories(f.ctx, account, []InstagramStory{stub}, true); err != nil {
		t.Fatal(err)
	}
	scope := map[string]bool{account: true}
	got, err := f.g.PersonStoriesInAccounts(f.ctx, person, scope)
	if err != nil || len(got) != 1 || got[0].BlobRef != story.BlobRef || !got[0].Viewed || got[0].Stub || got[0].CanMarkSeen {
		t.Fatalf("story result %+v, %v", got, err)
	}
	got, err = f.g.PersonStoriesInAccounts(f.ctx, person, map[string]bool{"instagram:3002": true})
	if err != nil || len(got) != 0 {
		t.Fatalf("story leaked across profiles %+v, %v", got, err)
	}
	rings, err := f.g.StoryPeopleInAccounts(f.ctx, scope)
	if err != nil || len(rings) != 1 || rings[0].UnseenTS != 0 {
		t.Fatalf("provider seen state missing %+v, %v", rings, err)
	}
	if err := f.g.SaveInstagramStories(f.ctx, account, nil, true); err != nil {
		t.Fatal(err)
	}
	got, err = f.g.PersonStoriesInAccounts(f.ctx, person, scope)
	if err != nil || len(got) != 0 {
		t.Fatalf("removed story remained visible %+v, %v", got, err)
	}
}

func TestInstagramRefreshWaitAndStop(t *testing.T) {
	f := newFixture(t)
	f.on()
	const account = "instagram:3001"
	if due, err := f.g.InstagramRefreshStart(f.ctx, account, InstagramRefreshPoll); err != nil || due {
		t.Fatalf("periodic refresh started on first sight: %v %v", due, err)
	}
	if due, err := f.g.InstagramRefreshStart(f.ctx, "instagram:3002", InstagramRefreshManual); err != nil || !due {
		t.Fatalf("manual refresh should start: %v %v", due, err)
	}
	if due, err := f.g.InstagramRefreshStart(f.ctx, "instagram:3002", InstagramRefreshManual); err != nil || due {
		t.Fatalf("manual refresh was not spaced: %v %v", due, err)
	}
	if due, err := f.g.InstagramMediaReadStart(f.ctx, account, "ig:story-a"); err != nil || !due {
		t.Fatalf("first media read should start: %v %v", due, err)
	}
	if due, err := f.g.InstagramMediaReadStart(f.ctx, account, "ig:story-a"); err != nil || due {
		t.Fatalf("media reads were not spaced: %v %v", due, err)
	}
	if err := f.g.InstagramStop(f.ctx, account, time.Hour); err != nil {
		t.Fatal(err)
	}
	if f.g.InstagramReadAllowed(f.ctx, account) {
		t.Fatal("lazy load ignored provider backoff")
	}
	for _, trigger := range []InstagramRefreshTrigger{InstagramRefreshPoll, InstagramRefreshForeground, InstagramRefreshManual} {
		if due, err := f.g.InstagramRefreshStart(f.ctx, account, trigger); err != nil || due {
			t.Fatalf("refresh ignored backoff, trigger %v: %v %v", trigger, due, err)
		}
	}
	if due, err := f.g.InstagramNotesStart(f.ctx, account); err != nil || due {
		t.Fatalf("Notes ignored provider backoff: %v %v", due, err)
	}
}

func TestInstagramRefreshTriggersShareAnAttemptAndNotesHaveTheirOwnBudget(t *testing.T) {
	f := newFixture(t)
	f.on()
	start := f.now
	const account = "instagram:3001"
	checkTray := func(after time.Duration, account string, trigger InstagramRefreshTrigger, want bool) {
		t.Helper()
		f.g.Now = func() time.Time { return start.Add(after) }
		if got, err := f.g.InstagramRefreshStart(f.ctx, account, trigger); err != nil || got != want {
			t.Fatalf("tray at %v, trigger %v, got %v want %v: %v", after, trigger, got, want, err)
		}
	}
	checkNotes := func(after time.Duration, account string, want bool) {
		t.Helper()
		f.g.Now = func() time.Time { return start.Add(after) }
		if got, err := f.g.InstagramNotesStart(f.ctx, account); err != nil || got != want {
			t.Fatalf("Notes at %v, got %v want %v: %v", after, got, want, err)
		}
	}
	checkTray(0, account, InstagramRefreshForeground, true)
	checkNotes(0, account, true)
	checkTray(0, "instagram:3002", InstagramRefreshForeground, true)
	checkNotes(0, "instagram:3002", true)
	checkTray(4*time.Minute, account, InstagramRefreshManual, false)
	checkTray(5*time.Minute, account, InstagramRefreshManual, true)
	checkNotes(5*time.Minute, account, false)
	checkTray(34*time.Minute, account, InstagramRefreshForeground, false)
	checkTray(35*time.Minute, account, InstagramRefreshForeground, true)
	checkNotes(35*time.Minute, account, false)
	checkTray(time.Hour, account, InstagramRefreshPoll, false)
	checkNotes(time.Hour, account, true)
}

func TestInstagramMediaPacesEachAccountAndRepeatedItem(t *testing.T) {
	f := newFixture(t)
	f.on()
	start := f.now
	const account = "instagram:3001"
	check := func(after time.Duration, account, key string, want bool) {
		t.Helper()
		f.g.Now = func() time.Time { return start.Add(after) }
		if got, err := f.g.InstagramMediaReadStart(f.ctx, account, key); err != nil || got != want {
			t.Fatalf("at %v, got %v want %v: %v", after, got, want, err)
		}
	}
	check(0, account, "ig:a", true)
	check(0, "instagram:3002", "ig:a", true)
	check(time.Second, account, "ig:b", false)
	check(3*time.Second, account, "ig:b", true)
	check(6*time.Second, account, "ig:a", false)
	check(6*time.Second, account, "ig:c", true)
	check(29*time.Second, account, "ig:a", false)
	check(30*time.Second, account, "ig:a", true)
	if err := f.g.InstagramStop(f.ctx, account, 48*time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := f.g.InstagramStop(f.ctx, account, time.Hour); err != nil {
		t.Fatal(err)
	}
	check(time.Hour+time.Minute, account, "ig:c", false)
}

func TestInstagramForgetClearsDigestedItemPacingButKeepsProviderStop(t *testing.T) {
	f := newFixture(t)
	f.on()
	const account, key = "instagram:3001", "ig:fixture-story"
	if started, err := f.g.InstagramMediaReadStart(f.ctx, account, key); err != nil || !started {
		t.Fatalf("media attempt: %v %v", started, err)
	}
	db, err := f.g.conn(false)
	if err != nil {
		t.Fatal(err)
	}
	meta := "ig/media_routes/" + account
	if stored, err := metaGet(f.ctx, db, meta); err != nil || stored == "" || strings.Contains(stored, key) {
		t.Fatal("item pacing must keep a digest rather than a raw story key", err)
	}
	if err := f.g.InstagramStop(f.ctx, account, 24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := f.g.Forget(f.ctx, SourceInstagramStories); err != nil {
		t.Fatal(err)
	}
	if stored, err := metaGet(f.ctx, db, meta); err != nil || stored != "" || f.g.InstagramReadAllowed(f.ctx, account) {
		t.Fatal("forgetting Stories removed the wrong pacing state", err)
	}
}

func TestInstagramFirstRefreshKeepsNormalSpacing(t *testing.T) {
	f := newFixture(t)
	start := f.now
	const account = "instagram:3001"
	check := func(after time.Duration, trigger InstagramRefreshTrigger, want bool) {
		t.Helper()
		f.g.Now = func() time.Time { return start.Add(after) }
		if due, err := f.g.InstagramRefreshStart(f.ctx, account, trigger); err != nil || due != want {
			t.Fatalf("at %v, trigger %v: due %v, want %v, err %v", after, trigger, due, want, err)
		}
	}
	check(0, InstagramRefreshPoll, false)
	check(59*time.Second, InstagramRefreshPoll, false)
	check(time.Minute, InstagramRefreshPoll, true)
	check(2*time.Minute, InstagramRefreshPoll, false)
	check(time.Hour, InstagramRefreshPoll, false)
	check(time.Hour+time.Minute, InstagramRefreshPoll, true)
}

func TestStorySourceDefaultsPreserveExplicitOff(t *testing.T) {
	f := newFixture(t)
	for _, id := range []string{SourceStatus, SourceTGStories, SourceSignalStories, SourceInstagramStories} {
		if !f.g.SourceOn(f.ctx, id) {
			t.Errorf("unset source %s should default on", id)
		}
		if err := f.g.SetSourceOn(f.ctx, id, false); err != nil {
			t.Fatal(err)
		}
	}
	f.g.Close()
	reopened, err := New(f.dir, f.st.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	db, err := reopened.conn(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{SourceStatus, SourceTGStories, SourceSignalStories, SourceInstagramStories} {
		value, err := metaGet(f.ctx, db, "source/"+id)
		if err != nil || value != "off" || reopened.SourceOn(f.ctx, id) {
			t.Errorf("source %s did not persist an explicit off: %q, %v", id, value, err)
		}
	}
}

func TestInstagramLegacyMarkerAllowsOneEarlyRefresh(t *testing.T) {
	f := newFixture(t)
	start := f.now
	const account = "instagram:3001"
	if err := f.g.setMetaTime(f.ctx, "ig/refresh/"+account, start.Add(-3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	check := func(after time.Duration, want bool) {
		t.Helper()
		f.g.Now = func() time.Time { return start.Add(after) }
		if got, err := f.g.InstagramRefreshStart(f.ctx, account, InstagramRefreshPoll); err != nil || got != want {
			t.Fatalf("at %v: due %v, want %v, err %v", after, got, want, err)
		}
	}
	check(0, false)
	check(time.Minute, false)
	check(2*time.Minute, true)
	check(8*time.Minute, false)
	check(62*time.Minute, true)
}

func TestInstagramManualFirstRefreshPreventsEarlyBackgroundRetry(t *testing.T) {
	f := newFixture(t)
	start := f.now
	const account = "instagram:3001"
	if due, err := f.g.InstagramRefreshStart(f.ctx, account, InstagramRefreshManual); err != nil || !due {
		t.Fatalf("manual attempt: %v %v", due, err)
	}
	f.g.Now = func() time.Time { return start.Add(6 * time.Minute) }
	if due, err := f.g.InstagramRefreshStart(f.ctx, account, InstagramRefreshPoll); err != nil || due {
		t.Fatalf("premature background attempt: %v %v", due, err)
	}
}

func TestInstagramSeenTargetUsesLoadedItemAndReceivingAccount(t *testing.T) {
	f := newFixture(t)
	f.person("Alice", "engaged", "instagram/4101")
	const account = "instagram:3001"
	item := InstagramStory{Author: "4101", Identity: "4101", Reel: "4101", Media: "5101", Story: Story{
		Key: "ig:instagram:3001:4101:4101:5101", Network: "instagram",
		TS: f.now.Add(-time.Minute).UnixMilli(), Expire: f.now.Add(time.Hour).UnixMilli(), Stub: true,
	}}
	save := func() {
		t.Helper()
		if err := f.g.SaveInstagramStories(f.ctx, account, []InstagramStory{item}, false); err != nil {
			t.Fatal(err)
		}
	}
	save()
	scope := map[string]bool{account: true}
	if _, err := f.g.SeenTargetInAccounts(f.ctx, item.Key, scope); err == nil {
		t.Fatal("stub was eligible for a provider receipt")
	}
	item.Stub, item.BlobRef = false, "fixture"
	save()
	if _, err := f.g.SeenTargetInAccounts(f.ctx, item.Key, map[string]bool{"instagram:3002": true}); err == nil {
		t.Fatal("receipt crossed profile scope")
	}
	target, err := f.g.SeenTargetInAccounts(f.ctx, item.Key, scope)
	if err != nil || target.ItemNativeID != item.Media || target.InstagramOwner != item.Author || target.InstagramReel != item.Reel || target.InstagramTaken != item.TS {
		t.Fatalf("wrong seen target %+v, %v", target, err)
	}
	for _, want := range []bool{true, false} {
		got, err := f.g.ClaimStoryReceipt(f.ctx, item.Key, target)
		if err != nil || got != want {
			t.Fatalf("claim returned %v, wanted %v: %v", got, want, err)
		}
	}
}
