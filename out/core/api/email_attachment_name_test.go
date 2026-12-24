package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"most/core/sources/gmail"
)

func TestSafeFileNameKeepsOrdinaryNames(t *testing.T) {
	for name, want := range map[string]string{
		"report.pdf":        "report.pdf",
		`C:\Users\a\b.txt`:  "b.txt",
		"dir/../notes.txt":  "notes.txt",
		`what?<now>.txt`:    "what__now_.txt",
		"  spaced name.txt": "spaced name.txt",
		"...":               "...",
		"":                  "",
		".":                 "",
		"..":                "",
		"a/..":              "",
	} {
		if got := safeFileName(name); got != want {
			t.Errorf("safeFileName(%q) = %q, want %q", name, got, want)
		}
	}
}

// A long name is cut between characters, so the saved file has a name every file system accepts.
func TestSafeFileNameCutsLongNamesBetweenCharacters(t *testing.T) {
	for _, name := range []string{
		"a" + strings.Repeat("é", 70) + ".pdf",
		strings.Repeat("文", 50) + ".txt",
		"ab" + strings.Repeat("🙂", 40) + ".png",
		strings.Repeat("ж", 100),
	} {
		got := safeFileName(name)
		if !utf8.ValidString(got) {
			t.Errorf("safeFileName(%q) = %q, which is not valid UTF-8", name, got)
		}
		if len(got) == 0 || len(got) > 120 {
			t.Errorf("safeFileName(%q) has %d bytes", name, len(got))
		}
		if ext := filepath.Ext(name); ext != "" && !strings.HasSuffix(got, ext) {
			t.Errorf("safeFileName(%q) = %q lost the extension", name, got)
		}
		if err := os.WriteFile(filepath.Join(t.TempDir(), got), nil, 0o600); err != nil {
			t.Errorf("safeFileName(%q) cannot be saved: %v", name, err)
		}
	}
}

// A dot name wrapped in spaces stays inside the attachment's own directory.
func TestAttachmentPathStaysInItsPartDirectory(t *testing.T) {
	c := &Core{cfg: Config{DataDir: t.TempDir()}}
	want := filepath.Join(c.cfg.DataDir, "blobs", "files", "7", "2")
	for _, name := range []string{" ..", ".. ", "\u00a0..\u00a0", " . ", "x/ .."} {
		path := c.attachmentPath(7, gmail.AttachmentPart{Part: "2", Name: name})
		if filepath.Dir(path) != want || filepath.Base(path) != "attachment" {
			t.Errorf("attachmentPath(%q) = %q, want a file in %q", name, path, want)
		}
	}
}
