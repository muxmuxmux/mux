package portablebackup

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestCleanupUnifiedRemovesOnlyExpiredPrivateStages(t *testing.T) {
	parent := t.TempDir()
	outside := t.TempDir()
	expired := time.Now().Add(-25 * time.Hour)
	recent := time.Now().Add(-23 * time.Hour)
	directory := func(root, name string, modified time.Time) {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "most.db"), []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(dir, modified, modified); err != nil {
			t.Fatal(err)
		}
	}

	const retained = unifiedTokenPrefix + "222"
	kept := []string{
		retained,
		unifiedTokenPrefix + "333",
		liveName,
		unifiedReviewDir,
		".most-restore-444",
		unifiedTokenPrefix + "12x",
		unifiedTokenPrefix,
		"documents",
	}
	for _, name := range kept {
		modified := expired
		if name == unifiedTokenPrefix+"333" {
			modified = recent
		}
		directory(parent, name, modified)
	}
	// More abandoned stages than one directory read returns.
	var abandoned []string
	for i := range 140 {
		name := unifiedTokenPrefix + strconv.Itoa(1000+i)
		abandoned = append(abandoned, name)
		directory(parent, name, expired)
	}
	plain := filepath.Join(parent, unifiedTokenPrefix+"555")
	if err := os.WriteFile(plain, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(plain, expired, expired); err != nil {
		t.Fatal(err)
	}
	directory(outside, "elsewhere", expired)
	link := filepath.Join(parent, unifiedTokenPrefix+"666")
	if err := os.Symlink(filepath.Join(outside, "elsewhere"), link); err != nil {
		t.Fatal(err)
	}
	kept = append(kept, filepath.Base(plain), filepath.Base(link))

	if err := CleanupUnified(parent, "most"); !errors.Is(err, errInvalid) {
		t.Fatalf("invalid retained token: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(parent, abandoned[0])); err != nil {
		t.Fatalf("rejected cleanup removed a stage: %v", err)
	}

	if err := CleanupUnified(parent, retained); err != nil {
		t.Fatal(err)
	}
	for _, name := range abandoned {
		if _, err := os.Lstat(filepath.Join(parent, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("abandoned stage %s remains: %v", name, err)
		}
	}
	for _, name := range kept {
		if _, err := os.Lstat(filepath.Join(parent, name)); err != nil {
			t.Fatalf("cleanup removed %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "elsewhere", "most.db")); err != nil {
		t.Fatalf("cleanup followed a link out of the parent: %v", err)
	}

	// Without a retained token the previously retained stage is abandoned too.
	if err := CleanupUnified(parent, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(parent, retained)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unretained stage remains: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(parent, unifiedTokenPrefix+"333")); err != nil {
		t.Fatalf("cleanup removed a recent stage: %v", err)
	}
}

func TestDiscardUnifiedRemovesOnlyItsOwnPreparedStage(t *testing.T) {
	parent := t.TempDir()
	stage := func(name, marker string) string {
		t.Helper()
		dir := filepath.Join(parent, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "most.db"), []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
		if marker != "" {
			if err := os.WriteFile(filepath.Join(dir, generationMarker), []byte(marker), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	const (
		prepared  = unifiedTokenPrefix + "101"
		unmarked  = unifiedTokenPrefix + "102"
		foreign   = unifiedTokenPrefix + "103"
		activated = unifiedTokenPrefix + "104"
		absent    = unifiedTokenPrefix + "105"
	)
	preparedDir := stage(prepared, prepared)
	unmarkedDir := stage(unmarked, "")
	foreignDir := stage(foreign, prepared)
	live := stage(liveName, activated)

	for _, token := range []string{"", liveName, "../" + prepared, unifiedReviewDir, ".most-restore-101", prepared + "/"} {
		if err := DiscardUnified(parent, token); !errors.Is(err, errInvalid) {
			t.Fatalf("token %q: %v", token, err)
		}
	}
	for _, token := range []string{unmarked, foreign} {
		if err := DiscardUnified(parent, token); !errors.Is(err, errInvalid) {
			t.Fatalf("stage %s without its own marker: %v", token, err)
		}
	}
	// A stage that is already gone, or already installed as the live store, has
	// nothing left to discard.
	for _, token := range []string{absent, activated} {
		if err := DiscardUnified(parent, token); err != nil {
			t.Fatalf("missing stage %s: %v", token, err)
		}
	}
	for _, dir := range []string{preparedDir, unmarkedDir, foreignDir, live} {
		if _, err := os.Stat(filepath.Join(dir, "most.db")); err != nil {
			t.Fatalf("rejected discard removed %s: %v", filepath.Base(dir), err)
		}
	}

	if err := DiscardUnified(parent, prepared); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(preparedDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("prepared stage remains: %v", err)
	}
	for _, dir := range []string{unmarkedDir, foreignDir, live} {
		if _, err := os.Stat(filepath.Join(dir, "most.db")); err != nil {
			t.Fatalf("discard removed %s: %v", filepath.Base(dir), err)
		}
	}
	if err := DiscardUnified(parent, prepared); err != nil {
		t.Fatalf("repeated discard: %v", err)
	}
}
