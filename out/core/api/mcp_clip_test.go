package api

import (
	"testing"
	"unicode/utf8"
)

func TestClipCutsOnARuneBoundary(t *testing.T) {
	for _, tc := range []struct {
		text string
		max  int
		want string
		cut  bool
	}{
		{"", 4, "", false},
		{"lunch", 10, "lunch", false},
		{"lunch", 5, "lunch", false},
		{"lunch", 3, "lun", true},
		{"lunch", 0, "", true},
		// "é" is two bytes and "日" is three: a limit inside one drops the whole character.
		{"café au lait", 4, "caf", true},
		{"café au lait", 5, "café", true},
		{"日本語", 4, "日", true},
		{"日本語", 2, "", true},
		{"日本語", 9, "日本語", false},
	} {
		got, cut := clip(tc.text, tc.max)
		if got != tc.want || cut != tc.cut || !utf8.ValidString(got) {
			t.Errorf("clip(%q, %d) = %q, %v; want %q, %v", tc.text, tc.max, got, cut, tc.want, tc.cut)
		}
	}
}
