package api

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"most/core/store"
)

func TestFacebookOwnerReviewedImportAndRevocation(t *testing.T) {
	c, _ := newBareCore(t)
	const owner = "messenger:owner-profile-fixture"
	const other = "messenger:second-profile-fixture"
	for i, id := range []string{owner, other} {
		if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: id, Network: "messenger", LoginID: []string{"900001", "900002"}[i], RemoteName: "Live account name", Kind: "chat"}); err != nil {
			t.Fatal(err)
		}
	}
	archive := func(uri, name string, mixed bool) string {
		t.Helper()
		filename := filepath.Join(t.TempDir(), "archive.zip")
		f, err := os.Create(filename)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		w, err := z.Create("personal_information/profile_information/profile_information.json")
		if err != nil {
			t.Fatal(err)
		}
		if err = json.NewEncoder(w).Encode(map[string]any{"profile_v2": map[string]any{"profile_uri": uri, "name": map[string]string{"full_name": name},
			"emails": map[string][]string{"emails": {"fixture@example.com"}}}}); err != nil {
			t.Fatal(err)
		}
		if mixed {
			w, err = z.Create("connections/friends/your_friends.json")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write([]byte(`{"friends_v2":[{"name":"Sample Friend","timestamp":1672531200}]}`)); err != nil {
				t.Fatal(err)
			}
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
		return filename
	}
	run := func(method string, p map[string]any) (any, error) {
		t.Helper()
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		out, _, err := c.handleDirectory(method, raw)
		return out, err
	}
	preview := func(account, path string) facebookOwnerPreview {
		t.Helper()
		res, err := run("directory.facebook_profile_preview", map[string]any{"account_id": account, "path": path})
		if err != nil {
			t.Fatal(err)
		}
		return res.(facebookOwnerPreview)
	}
	lookup := func(account string) *store.FacebookArchiveProfile {
		t.Helper()
		row, err := c.Store.FacebookArchiveProfile(c.ctx, account)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	save := func(account, path, digest string) (any, error) {
		return run("directory.import", map[string]any{"account_id": account, "path": path, "include_owner_profile": true, "owner_profile_digest": digest})
	}
	path := archive("https://www.facebook.com/synthetic.handle", "Archive Owner", true)
	p := preview(owner, path)
	if p.State != "archive_only" || p.People != 1 || p.Digest == "" || lookup(owner) != nil {
		t.Fatalf("preview committed or invalid: %+v", p)
	}
	if _, err := save(owner, archive("https://www.facebook.com/synthetic.handle", "Different Owner", true), p.Digest); err == nil {
		t.Fatal("changed private fields accepted")
	}
	if _, err := save(other, path, p.Digest); err == nil {
		t.Fatal("preview replay accepted for another owner")
	}
	for range 2 {
		if _, err := save(owner, path, p.Digest); err != nil {
			t.Fatal(err)
		}
	}
	if stored := lookup(owner); stored == nil || stored.Verification != "archive_only" || stored.Name != "Archive Owner" || lookup(other) != nil {
		t.Fatalf("unexpected owner projection: %+v", stored)
	}
	account, err := c.Store.GetAccount(c.ctx, owner)
	if err != nil || account.RemoteName != "Live account name" {
		t.Fatal("live account overwritten")
	}
	exact := archive("https://www.facebook.com/profile.php?id=900001", "Exact Owner", false)
	if p := preview(owner, exact); p.State != "verified" || p.People != 0 {
		t.Fatalf("numeric preview: %+v", p)
	}
	if p := preview(other, exact); p.State != "mismatch" || p.Digest != "" {
		t.Fatalf("mismatch preview: %+v", p)
	}
	if _, err := save(other, exact, p.Digest); !errors.Is(err, store.ErrFacebookProfileOwner) {
		t.Fatalf("mismatch import: %v", err)
	}
	if _, err := save(owner, exact, preview(owner, exact).Digest); err != nil {
		t.Fatal(err)
	}
	status, err := c.Store.FileImportStatus(c.ctx, store.FileImportAccountID(owner))
	if err != nil || status.People != 1 {
		t.Fatalf("profile-only import changed friends: %+v %v", status, err)
	}
	if _, err := run("directory.remove_import", map[string]any{"account_id": owner}); err != nil {
		t.Fatal(err)
	}
	if lookup(owner) != nil {
		t.Fatal("removed profile still visible")
	}
}
