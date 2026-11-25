package logos

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"most/core/logos/logostest"
)

// rectPNG is a one-colour PNG of w × h.
func rectPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0x90
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// fakeSite is an HTTPS site serving a home page and files, recording every request.
type fakeSite struct {
	srv   *httptest.Server
	mu    sync.Mutex
	reqs  []*http.Request
	files map[string][]byte
}

func newFakeSite(t *testing.T, home string, files map[string][]byte) *fakeSite {
	t.Helper()
	s := &fakeSite{files: files}
	s.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r)
		s.mu.Unlock()
		if r.URL.Path == "/" && home != "" {
			http.SetCookie(w, &http.Cookie{Name: "visitor", Value: "1", Path: "/"})
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(home))
			return
		}
		if b, ok := s.files[r.URL.Path]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *fakeSite) fetcher() *Fetcher {
	return &Fetcher{HTTP: s.srv.Client(), SiteURL: func(string) string { return s.srv.URL + "/" }}
}

func (s *fakeSite) requested(path string) *http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.reqs {
		if r.URL.Path == path {
			return r
		}
	}
	return nil
}

func pngSide(t *testing.T, b []byte) (int, int) {
	t.Helper()
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Width, cfg.Height
}

// TestFaviconPicksSharpest (sender-logos.md "Website icons"): the largest square icon of at least
// 96 px wins over a small favicon; an apple-touch-icon wins at equal size; a safe SVG is rasterised
// sharp, an unsafe one skipped; og:image counts only when square.
func TestFaviconPicksSharpest(t *testing.T) {
	ctx := context.Background()
	unsafeSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><script>alert(1)</script><rect width="10" height="10"/></svg>`)
	files := map[string][]byte{
		"/small.png":   rectPNG(32, 32),
		"/apple.png":   rectPNG(180, 180),
		"/same.png":    rectPNG(180, 180),
		"/logo.svg":    []byte(logostest.SVG),
		"/bad.svg":     unsafeSVG,
		"/wide.png":    rectPNG(1200, 630),
		"/square.png":  rectPNG(400, 400),
		"/favicon.ico": testICO(32),
	}
	for name, c := range map[string]struct {
		head, want string
		side       int
	}{
		"apple over a small icon": {`<link rel="icon" sizes="32x32" href="/small.png"><link rel="apple-touch-icon" href="/apple.png">`, "/apple.png", 180},
		"apple at equal size":     {`<link rel="icon" sizes="180x180" href="/same.png"><link rel="apple-touch-icon" sizes="180x180" href="/apple.png">`, "/apple.png", 180},
		"safe svg is largest":     {`<link rel="apple-touch-icon" href="/apple.png"><link rel="icon" type="image/svg+xml" href="/logo.svg">`, "/logo.svg", LogoPixels},
		"unsafe svg skipped":      {`<link rel="apple-touch-icon" href="/apple.png"><link rel="icon" href="/bad.svg">`, "/apple.png", 180},
		"wide og:image ignored":   {`<meta property="og:image" content="/wide.png"><link rel="icon" sizes="32x32" href="/small.png">`, "/small.png", 32},
		"square og:image":         {`<meta property="og:image" content="/square.png"><link rel="icon" sizes="32x32" href="/small.png">`, "/square.png", LogoPixels},
		"square itemprop image":   {`<meta itemprop="image" content="/square.png">`, "/square.png", LogoPixels},
		"only favicon.ico":        {``, "/favicon.ico", 32},
	} {
		site := newFakeSite(t, "<html><head>"+c.head+"</head><body></body></html>", files)
		r := site.fetcher().Favicon(ctx, "brand.example")
		if r.Status != "ok" || !strings.HasSuffix(r.Detail, c.want) {
			t.Errorf("%s: %+v", name, r.Detail)
			continue
		}
		if w, h := pngSide(t, r.PNG); w != c.side || h != c.side {
			t.Errorf("%s: %d×%d, want %d", name, w, h, c.side)
		}
	}
}

// TestFaviconWWWAndPrivacy: with no icon links on https://<domain>/, the www home page is read;
// requests carry the neutral User-Agent, never a cookie the site set, and no tracking parameters.
func TestFaviconWWWAndPrivacy(t *testing.T) {
	bare := newFakeSite(t, "<html><head></head><body></body></html>", nil)
	www := newFakeSite(t, `<html><head><link rel="apple-touch-icon" sizes="192x192" href="/apple.png?v=3&utm_source=mail&fbclid=x#top"></head></html>`,
		map[string][]byte{"/apple.png": rectPNG(192, 192)})
	f := &Fetcher{HTTP: bare.srv.Client(), SiteURL: func(host string) string {
		if strings.HasPrefix(host, "www.") {
			return www.srv.URL + "/"
		}
		return bare.srv.URL + "/"
	}}
	// One client trusts both test servers' certificates.
	pool := bare.srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	pool.AddCert(www.srv.Certificate())
	r := f.Favicon(context.Background(), "brand.example")
	if r.Status != "ok" || !strings.Contains(r.Detail, "/apple.png") {
		t.Fatalf("favicon = %+v", r)
	}
	req := www.requested("/apple.png")
	if req == nil {
		t.Fatal("the www icon was not fetched")
	}
	if q := req.URL.Query(); q.Get("v") != "3" || q.Has("utm_source") || q.Has("fbclid") {
		t.Fatalf("icon query = %q", req.URL.RawQuery)
	}
	if req.Header.Get("Cookie") != "" || req.UserAgent() != "most-logos/1" {
		t.Fatalf("icon request headers = %v", req.Header)
	}
}

func TestIconCandidatesOrder(t *testing.T) {
	page := []byte(`<link rel="icon" sizes="16x16 32x32" href="/a.png"><link rel="icon" sizes="200x100" href="/wide.png">` +
		`<link rel="mask-icon" href="/mask.svg" color="#000"><link rel="apple-touch-icon" sizes="256x256" href="/apple.png">` +
		`<meta property="og:image" content="https://cdn.other.example/og.png"><meta property="og:image" content="/og.png">`)
	base, _ := url.Parse("https://brand.example/")
	got := IconCandidates(page, base)
	var urls []string
	for _, c := range got {
		urls = append(urls, strings.TrimPrefix(c.URL, "https://brand.example"))
	}
	want := "/apple.png /mask.svg /a.png https://cdn.other.example/og.png /og.png"
	if strings.Join(urls, " ") != want {
		t.Fatalf("candidates = %v, want %s", urls, want)
	}
}
