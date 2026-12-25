package gphotos

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestImportNonSeekable: a descriptor that cannot seek (a pipe, as some document providers give)
// is read as a stream, tgz and zip alike.
func TestImportNonSeekable(t *testing.T) {
	for name, data := range map[string][]byte{"takeout-p-001.tgz": tgz(t, library()), "takeout-p-002.zip": zipOf(t, library(), true)} {
		st := newStore(t)
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			_, _ = w.Write(data)
			w.Close()
		}()
		p, c, err := ImportFile(context.Background(), st, r, name, OriginFile, nil, nil)
		if err != nil || p.State != StateDone || c.New != 4 {
			t.Errorf("%s: %+v %+v %v", name, p, c, err)
		}
	}
	// Something that is not an archive says so.
	st := newStore(t)
	r, w, _ := os.Pipe()
	go func() { _, _ = w.Write([]byte("<html>not an archive</html>")); w.Close() }()
	p, _, err := ImportFile(context.Background(), st, r, "takeout-p-003.zip", OriginFile, nil, nil)
	if !errors.Is(err, ErrNotArchive) || p.Error != "This file isn't a Takeout zip or tgz" {
		t.Errorf("%+v %v", p, err)
	}
}

// TestImportClosedFile: a file closed under the reader says it couldn't be read.
func TestImportClosedFile(t *testing.T) {
	st := newStore(t)
	f, err := os.CreateTemp(t.TempDir(), "takeout-c-*.tgz")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write(tgz(t, library()))
	f.Close()
	_, _, err = ImportFile(context.Background(), st, f, "takeout-c-001.tgz", OriginFile, nil, nil)
	if !errors.Is(err, ErrUnreadable) {
		t.Errorf("%v", err)
	}
}

// TestStoppedStreamEndsBetweenBatches: a stopped import of a tgz or a pipe ends at its next read,
// with no batch of sidecars to wait for, and its part is stopped, not failed.
func TestStoppedStreamEndsBetweenBatches(t *testing.T) {
	es := append(library()[:2:2], entry{"Takeout/Google Photos/Photos from 2019/IMG_9999.jpg", blob(1 << 20)})
	for _, piped := range []bool{true, false} {
		st := newStore(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		path := filepath.Join(t.TempDir(), "takeout-e-001.tgz")
		if err := os.WriteFile(path, tgz(t, es), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if piped {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			f.Close()
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			go func() {
				_, _ = w.Write(data)
				w.Close()
			}()
			f = r
		}
		cancelled := false
		// The clock is read when the part is recorded as being read, before the archive is.
		now := func() time.Time {
			if !cancelled && count(t, st, `SELECT COUNT(*) FROM most_gphotos_part`) > 0 {
				cancelled = true
				defer cancel()
			}
			return time.Now()
		}
		p, _, err := ImportFile(ctx, st, f, "takeout-e-001.tgz", OriginFile, now, nil)
		if !errors.Is(err, context.Canceled) || p == nil || p.State != StateQueued || p.Error != "Stopped" || p.Bytes != 0 {
			t.Errorf("piped %v: %+v %v", piped, p, err)
		}
	}
}
