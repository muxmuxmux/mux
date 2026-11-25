package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"most/core/logos"
	"most/core/logos/logostest"
	"most/core/store"
)

// TestSenderLogosEndToEnd (sender-logos.md): with fake DNS and HTTPS servers, the lookup poll
// fetches BIMI only for authenticated, not blocked domains; a VMC logo becomes the person's picture
// with the verified mark; the picker fetches a website icon on demand with website icons off, and
// pinning it applies it.
func TestSenderLogosEndToEnd(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	now := time.Now().UnixMilli()

	pki := logostest.NewPKI(t, "Test")
	svg := []byte(logostest.SVG)
	chain := pki.LeafPEM(t, logostest.Leaf{SANs: []string{"bank.example"}, MarkType: "Registered Mark",
		NotAfter: time.Now().Add(time.Hour), Logo: svg, EKU: true})
	icon := image.NewRGBA(image.Rect(0, 0, 48, 48))
	for i := range icon.Pix {
		icon.Pix[i] = 0x80
	}
	var iconPNG bytes.Buffer
	_ = png.Encode(&iconPNG, icon)
	var siteHits int
	mux := http.NewServeMux()
	mux.HandleFunc("/logo.svg", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(svg) })
	mux.HandleFunc("/vmc.pem", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(chain) })
	mux.HandleFunc("/apple-touch-icon.png", func(w http.ResponseWriter, _ *http.Request) { siteHits++; _, _ = w.Write(iconPNG.Bytes()) })
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	dns := &logostest.DNS{Records: map[string][]string{
		"default._bimi.bank.example":   {"v=BIMI1; l=" + srv.URL + "/logo.svg; a=" + srv.URL + "/vmc.pem"},
		"_dmarc.bank.example":          {"v=DMARC1; p=reject"},
		"default._bimi.failed.example": {"v=BIMI1; l=" + srv.URL + "/logo.svg; a=" + srv.URL + "/vmc.pem"},
	}}
	c.logos.fetcher = &logos.Fetcher{DNS: dns, HTTP: srv.Client(), Roots: pki.Pool, SiteURL: func(string) string { return srv.URL + "/" }}

	sender := func(addr string, result string) int64 {
		t.Helper()
		id, _, err := c.Store.EnsureIdentity(ctx, "gmail", addr, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Store.AddIdentityKey(ctx, id, "email", addr); err != nil {
			t.Fatal(err)
		}
		if result != "" {
			d := logos.DomainOf(addr)
			if err = c.Store.RecordSenderAuth(ctx, addr, d, logos.OrgDomain(d), result, now); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	bank := sender("alerts@bank.example", "pass")
	shop := sender("orders@mail.shop.example", "pass")
	sender("someone@unauth.example", "")
	sender("billing@failed.example", "fail")
	if _, err := c.people.Recompute(ctx); err != nil {
		t.Fatal(err)
	}
	personOf := func(identity int64) int64 {
		t.Helper()
		var res struct {
			PersonID int64 `json:"person_id"`
		}
		_ = json.Unmarshal(call(t, c, "person.of_identity", map[string]int64{"identity_id": identity}), &res)
		return res.PersonID
	}
	type person struct {
		Avatar       string `json:"avatar"`
		LogoVerified bool   `json:"logo_verified"`
	}
	get := func(pid int64) person {
		t.Helper()
		var p person
		_ = json.Unmarshal(call(t, c, "person.get", map[string]int64{"person_id": pid}), &p)
		return p
	}

	if more := c.logosPass(ctx); more {
		t.Fatal("more lookups left")
	}
	asked := dns.Asked()
	if !slices.Contains(asked, "default._bimi.bank.example") || !slices.Contains(asked, "default._bimi.shop.example") {
		t.Fatalf("asked %v", asked)
	}
	for _, n := range asked {
		if strings.Contains(n, "unauth.example") || strings.Contains(n, "failed.example") {
			t.Fatalf("looked up %s, which is not an authenticated domain", n)
		}
	}
	if siteHits != 0 {
		t.Fatal("a website icon was fetched with website icons off")
	}
	bp := get(personOf(bank))
	if !strings.HasPrefix(bp.Avatar, "mxc://") || !bp.LogoVerified {
		t.Fatalf("bank = %+v", bp)
	}
	// A second pass the same day looks nothing up again.
	n := len(dns.Asked())
	c.logosPass(ctx)
	if len(dns.Asked()) != n {
		t.Fatal("looked up again within a day")
	}

	// The picker: the shop's website icon is fetched on demand, though website icons are off.
	sp := personOf(shop)
	if a := get(sp).Avatar; a != "" {
		t.Fatalf("shop before = %q", a)
	}
	var opts struct {
		BIMI          *logoOption `json:"bimi"`
		Favicon       *logoOption `json:"favicon"`
		FaviconStatus string      `json:"favicon_status"`
	}
	_ = json.Unmarshal(call(t, c, "person.logos", map[string]any{"person_id": sp, "fetch": true}), &opts)
	if opts.Favicon == nil || opts.Favicon.Domain != "shop.example" || opts.Favicon.Status != "ok" || opts.BIMI != nil || siteHits != 1 {
		t.Fatalf("shop options = %+v %+v, hits %d", opts.Favicon, opts.BIMI, siteHits)
	}
	if a := get(sp).Avatar; a != "" {
		t.Fatalf("an unpinned icon shown with website icons off: %q", a)
	}
	call(t, c, "person.set_photo", map[string]any{"person_id": sp, "logo": "favicon"})
	if a := get(sp).Avatar; a != opts.Favicon.Avatar {
		t.Fatalf("pinned icon = %q, want %q", a, opts.Favicon.Avatar)
	}
	// The bank's options offer its verified BIMI logo; turning BIMI off removes it.
	_ = json.Unmarshal(call(t, c, "person.logos", map[string]any{"person_id": personOf(bank)}), &opts)
	if opts.BIMI == nil || !opts.BIMI.Verified {
		t.Fatalf("bank options = %+v", opts.BIMI)
	}
	call(t, c, "logos.set_settings", map[string]any{"bimi": false})
	if a := get(personOf(bank)).Avatar; a != "" {
		t.Fatalf("bimi off: bank = %q", a)
	}
}

// TestWebsiteIconsRecheckedOnce (sender-logos.md "Lookups and caching"): after the way icons are
// found changed, every cached website icon is due once, keeping its picture until it is redone.
func TestWebsiteIconsRecheckedOnce(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	set := func() {
		t.Helper()
		if err := c.Store.SetSenderLogo(ctx, &store.SenderLogo{OrgDomain: "shop.example", Kind: store.LogoFavicon,
			Status: store.LogoOK, Blob: "mxc://x/icon", CheckedTS: time.Now().UnixMilli()}); err != nil {
			t.Fatal(err)
		}
	}
	set()
	c.recheckWebsiteIcons(ctx)
	if !c.logoDue(ctx, "shop.example", store.LogoFavicon) {
		t.Fatal("cached icon not due after the rules changed")
	}
	if l, _ := c.Store.SenderLogo(ctx, "shop.example", store.LogoFavicon); !l.Usable() {
		t.Fatalf("cached icon lost: %+v", l)
	}
	set()
	c.recheckWebsiteIcons(ctx)
	if c.logoDue(ctx, "shop.example", store.LogoFavicon) {
		t.Fatal("icons re-checked twice")
	}
}

// TestLogosTurnedOnSoon(sender-logos.md "Lookups and caching"): turning website icons on schedules
// a pass within seconds; while a pass runs, another is asked for right after it.
func TestLogosTurnedOnSoon(t *testing.T) {
	c, _ := newBareCore(t)
	c.logos.mu.Lock()
	c.logos.next = c.now().Add(time.Hour)
	c.logos.mu.Unlock()
	call(t, c, "logos.set_settings", map[string]any{"favicon": true})
	c.logos.mu.Lock()
	next := c.logos.next
	c.logos.running, c.logos.next = true, c.now().Add(time.Hour)
	c.logos.mu.Unlock()
	if d := next.Sub(c.now()); d > logosOnDelay {
		t.Fatalf("next pass in %v", d)
	}
	call(t, c, "logos.set_settings", map[string]any{"bimi": true})
	c.logos.mu.Lock()
	again := c.logos.again
	c.logos.running = false
	c.logos.mu.Unlock()
	if !again {
		t.Fatal("no pass asked for after the running one")
	}
}
