package api

import (
	"runtime/debug"
	"testing"
)

// TestMappingBuildNamesOnlyCleanRevisions: a build with local changes, or without a recorded
// revision, has no name, so its start checks every stored message.
func TestMappingBuildNamesOnlyCleanRevisions(t *testing.T) {
	setting := func(k, v string) debug.BuildSetting { return debug.BuildSetting{Key: k, Value: v} }
	for _, c := range []struct {
		settings []debug.BuildSetting
		want     string
	}{
		{nil, ""},
		{[]debug.BuildSetting{setting("vcs.revision", "abc")}, ""},
		{[]debug.BuildSetting{setting("vcs.revision", "abc"), setting("vcs.modified", "true")}, ""},
		{[]debug.BuildSetting{setting("vcs.revision", "abc"), setting("vcs.modified", "false")}, "abc"},
	} {
		if got := cleanRevision(c.settings); got != c.want {
			t.Errorf("%v: %q, want %q", c.settings, got, c.want)
		}
	}
}
