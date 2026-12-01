package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"go.mau.fi/mautrix-meta/pkg/metaid"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"most/core/localmx"
	"most/core/networks"
	"most/core/store"
)

type deliveryFixtureLogin struct{ bridgev2.NetworkAPI }

func (deliveryFixtureLogin) IsLoggedIn() bool { return true }
func (deliveryFixtureLogin) Disconnect()      {}

func TestVerifiedInstagramWholeDeliveryAndRejectedPartReceipts(t *testing.T) {
	t.Setenv("HOME", os.Getenv("HOME"))
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	c, _ := newBareCore(t)
	net, e := networks.Get("instagram")
	if e != nil {
		t.Fatal(e)
	}
	c.mu.Lock()
	c.bridges["instagram"] = &bridgeHandle{net: net}
	c.mu.Unlock()
	if e = c.startBridge("instagram"); e != nil {
		t.Fatal(e)
	}
	h, e := c.bridge("instagram")
	if e != nil {
		t.Fatal(e)
	}
	user, e := h.br.GetUserByMXID(c.ctx, localmx.OwnerMXID)
	if e != nil {
		t.Fatal(e)
	}
	_, e = user.NewLogin(c.ctx, &database.UserLogin{ID: "96320002", Metadata: &metaid.UserLoginMetadata{IGID: "75310002"}}, &bridgev2.NewLoginParams{LoadUserLogin: func(_ context.Context, l *bridgev2.UserLogin) error { l.Client = deliveryFixtureLogin{}; return nil }})
	if e != nil {
		t.Fatal(e)
	}
	const owner = "instagram:whole-delivery-fixture"
	if e = c.Store.UpsertAccount(c.ctx, &store.Account{ID: owner, Network: "instagram", BridgeID: "instagram", LoginID: "96320002", Kind: "chat"}); e != nil {
		t.Fatal(e)
	}
	if _, e = c.Store.AcceptFileExport(c.ctx, owner); e != nil {
		t.Fatal(e)
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("connections/followers_and_following/followers_1.json")
	f.Write([]byte(`[{"string_list_data":[{"href":"https://www.instagram.com/alice_fixture","value":"alice_fixture","timestamp":1704067200}]}]`))
	z.Close()
	data := b.Bytes()
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	requests := 0
	mode := "invalid206"
	http.DefaultTransport = archiveCollectionTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.URL.Host != "bigzipfiles.instagram.com" || r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" || r.Header.Get("Range") == "" {
			t.Fatal("delivery scope/credentials changed")
		}
		if mode == "invalid206" {
			return &http.Response{StatusCode: 206, Header: http.Header{"Content-Range": {"bytes 1-2/100"}}, Body: unreadArchiveBody{t}}, nil
		}
		body := data
		if mode == "nonzip" {
			body = bytes.Repeat([]byte{'x'}, 32)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}, nil
	})
	key, manifest := strings.Repeat("c", 64), strings.Repeat("d", 64)
	var row store.FileArchiveHistory
	if e = json.Unmarshal(call(t, c, "directory.archive_collection", map[string]any{"account_id": owner, "archive_key": key, "manifest_digest": manifest, "part_count": 1}), &row); e != nil {
		t.Fatal(e)
	}
	p := providerArchiveRequest{AccountID: owner, CollectionKey: key, ManifestDigest: manifest, PartCount: 1, PartIndex: 1, URL: "https://bigzipfiles.instagram.com/fixture", InstagramDeliveryProfile: metaExportProfileDigest("instagram", "75310002")}
	for _, bad := range []string{"invalid206", "nonzip"} {
		mode = bad
		before := requests
		result, e := c.importProviderArchive(p)
		if e != nil || result["issue"] != "ranges" || requests != before+1 {
			t.Fatal("invalid delivery accepted or retried")
		}
		collection, e := c.Store.MetaArchiveCollection(c.ctx, owner, key, manifest, 1)
		if e != nil || collection.CompletedParts != 0 {
			t.Fatal("invalid delivery created receipt")
		}
	}
	mode = "valid"
	before := requests
	result, e := c.importProviderArchive(p)
	if e != nil || result["collection_state"] != "complete" || requests != before+1 {
		t.Fatalf("valid whole delivery result=%v error=%T", result, e)
	}
	status, e := c.Store.FileImportStatus(c.ctx, store.FileImportAccountID(owner))
	if e != nil || status.People != 1 {
		t.Fatal("valid archive not imported")
	}
	before = requests
	result, e = c.importProviderArchive(p)
	if e != nil || requests > before+1 {
		t.Fatal("duplicate delivery unsafe")
	}
	status, e = c.Store.FileImportStatus(c.ctx, store.FileImportAccountID(owner))
	if e != nil || status.People != 1 {
		t.Fatal("duplicate people")
	}
	files, e := os.ReadDir(c.cfg.CacheDir)
	if e != nil {
		t.Fatal(e)
	}
	for _, f := range files {
		if strings.HasPrefix(f.Name(), "provider-zip-") {
			t.Fatal("spool leaked")
		}
	}
}
