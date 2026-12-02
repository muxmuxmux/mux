package api

import (
	"os"
	"testing"
)

func TestForegroundRequestsStoryRefresh(t *testing.T) {
	// New points TMPDIR (and HOME if unset) at the core's folders; restore them for later tests.
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	dir := t.TempDir()
	core, err := New(Config{DataDir: dir, LogLevel: "debug", Networks: []string{"none"}})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Shutdown()
	var requests int
	previous := storyRefresh
	storyRefresh = func(*Core) { requests++ }
	defer func() { storyRefresh = previous }()

	call(t, core, "app.visible", map[string]bool{"visible": false})
	if requests != 0 {
		t.Fatalf("leaving the foreground asked for stories %d times", requests)
	}
	call(t, core, "app.visible", map[string]bool{"visible": true})
	call(t, core, "app.visible", map[string]bool{"visible": true})
	if requests != 2 {
		t.Fatalf("each open or resume should ask once (spacing is per provider), got %d", requests)
	}
	// The real request returns at once with Graph off and no linked accounts.
	storyRefresh = previous
	call(t, core, "app.visible", map[string]bool{"visible": true})
}
