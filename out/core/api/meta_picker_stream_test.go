package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"most/core/store"
)

func TestMetaManualPickerImportFromStream(t *testing.T) {
	for _, tc := range []struct {
		name, network, entry, data string
	}{
		{"facebook", "messenger", "connections/friends/your_friends.json", `{"friends_v2":[{"name":"Alice Example"}]}`},
		{"instagram", "instagram", "connections/followers_and_following/followers_1.json", `{"title":"","media_list_data":[],"string_list_data":[{"value":"alice_example","timestamp":1704067200}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newBareCore(t)
			owner := tc.network + ":fixture"
			if err := c.Store.UpsertAccount(t.Context(), &store.Account{ID: owner, Network: tc.network, Kind: "chat"}); err != nil {
				t.Fatal(err)
			}
			var data bytes.Buffer
			z := zip.NewWriter(&data)
			entry, err := z.Create(tc.entry)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = entry.Write([]byte(tc.data)); err != nil {
				t.Fatal(err)
			}
			if err = z.Close(); err != nil {
				t.Fatal(err)
			}
			importStream := func(data []byte) Response {
				t.Helper()
				r, w, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				defer r.Close()
				go func() { defer w.Close(); _, _ = w.Write(data) }()
				raw, _ := json.Marshal(map[string]any{"method": "directory.import", "params": map[string]any{"account_id": owner, "fd": int(r.Fd())}})
				var resp Response
				if err = json.Unmarshal(c.Call(raw), &resp); err != nil {
					t.Fatal(err)
				}
				return resp
			}
			if got := importStream(data.Bytes()); !got.OK {
				t.Fatalf("valid streamed import failed: %s", got.Error)
			}
			status := call(t, c, "directory.import_status", map[string]any{"account_id": owner})
			var parsed store.FileImportStatus
			if err = json.Unmarshal(status, &parsed); err != nil || parsed.People != 1 {
				t.Fatalf("status count=%d err=%v", parsed.People, err)
			}
			if got := importStream(data.Bytes()[:10]); got.OK {
				t.Fatal("truncated stream imported")
			}
			next := call(t, c, "directory.import_status", map[string]any{"account_id": owner})
			if !bytes.Equal(status, next) {
				t.Fatal("failed stream changed previous import")
			}
		})
	}
}

func TestMetaPickerStreamBoundsAndCleanup(t *testing.T) {
	cache := t.TempDir()
	for _, tc := range []struct {
		name    string
		payload string
		limit   int64
		stall   bool
		cancel  bool
		want    error
	}{
		{"exact", "1234", 4, false, false, nil},
		{"oversize", "12345", 4, false, false, errMetaPickerSize},
		{"stalled", "", 4, true, false, errMetaPickerIdle},
		{"cancel", "", 4, true, true, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			defer w.Close()
			if !tc.stall {
				if _, err = w.WriteString(tc.payload); err != nil {
					t.Fatal(err)
				}
				w.Close()
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.cancel {
				cancel()
			}
			stage, err := stageMetaPickerStream(ctx, r, cache, tc.limit, 20*time.Millisecond)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
			if stage != nil {
				defer stage.Close()
			}
			list, err := os.ReadDir(cache)
			if err != nil || len(list) != 0 {
				t.Fatalf("temporary files remain: %d (%v)", len(list), err)
			}
		})
	}
}

func TestMetaPickerKeepsSeekableFileDirect(t *testing.T) {
	cache := t.TempDir()
	file, err := os.CreateTemp(t.TempDir(), "seekable-*")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err = file.WriteString("larger than a stream budget of four bytes"); err != nil {
		t.Fatal(err)
	}
	if _, err = file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	direct, err := stageMetaPickerStream(t.Context(), file, cache, 4, time.Second)
	if err != nil || direct != file {
		t.Fatalf("seekable descriptor was staged: %v", err)
	}
}

// Data already waiting is read even when the wait's deadline has passed, as it has after the app
// was suspended during the transfer.
func TestMetaPickerReadsWaitingDataPastTheDeadline(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if _, err = w.WriteString("1234"); err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	if err = copyMetaPickerStream(t.Context(), &got, r, 16, -time.Second); !errors.Is(err, errMetaPickerIdle) || got.String() != "1234" {
		t.Fatalf("read %q before %v", got.String(), err)
	}
	w.Close()
	if err = copyMetaPickerStream(t.Context(), &got, r, 16, -time.Second); err != nil {
		t.Fatalf("the end of the stream = %v", err)
	}
}
