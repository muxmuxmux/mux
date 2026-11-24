package logos

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Lookups (sender-logos.md "BIMI", "Website icons", "Lookups and caching").

// Resolver looks up TXT records. The default is the system resolver (dns_android.go, dns_other.go).
type Resolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

// Result is one domain's lookup: a PNG when Status is "ok".
type Result struct {
	Status   string // "ok", "none" or "invalid"
	PNG      []byte
	Verified bool
	Detail   string
}

const (
	statusOK      = "ok"
	statusNone    = "none"
	statusInvalid = "invalid"
)

// Fetch limits.
const (
	maxEvidenceBytes = 64 << 10
	maxPageBytes     = 256 << 10
	maxIconBytes     = 512 << 10
	bimiTimeout      = 10 * time.Second
	iconTimeout      = 5 * time.Second
	maxRedirects     = 3
)

// Fetcher looks logos up. Zero fields take the defaults: the system resolver, a plain HTTPS client,
// the bundled roots and the clock.
type Fetcher struct {
	DNS   Resolver
	HTTP  *http.Client
	Roots *x509.CertPool
	Now   func() time.Time
	// SiteURL is a domain's home page URL; "https://<domain>/" by default (tests point it elsewhere).
	SiteURL func(domain string) string
}

func (f *Fetcher) dns() Resolver {
	if f.DNS != nil {
		return f.DNS
	}
	return SystemResolver()
}

func (f *Fetcher) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func (f *Fetcher) roots() *x509.CertPool {
	if f.Roots != nil {
		return f.Roots
	}
	return Roots()
}

// client returns an HTTP client that follows at most maxRedirects redirects, each to https, and
// for website icons only within the starting site.
func (f *Fetcher) client(timeout time.Duration, site string) *http.Client {
	base := f.HTTP
	if base == nil {
		base = &http.Client{}
	}
	c := *base
	c.Timeout = timeout
	c.Jar = nil
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != "https" {
			return errors.New("redirect away from https")
		}
		if site != "" && !sameSite(req.URL.Hostname(), site) {
			return errors.New("redirect to another site")
		}
		return nil
	}
	return &c
}

// get fetches an https URL's body, up to limit bytes; a longer body is an error.
func get(ctx context.Context, c *http.Client, u string, limit int64) ([]byte, string, error) {
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "https" {
		return nil, "", fmt.Errorf("not an https URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	// A neutral client name: the request says nothing about the user.
	req.Header.Set("User-Agent", "most-logos/1")
	resp, err := c.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(b)) > limit {
		return nil, "", fmt.Errorf("larger than %d bytes", limit)
	}
	return b, resp.Header.Get("Content-Type"), nil
}

// BIMI looks up an organisational domain's BIMI logo: its record, its enforced DMARC policy, the
// SVG and the mark certificate, all of which must pass (sender-logos.md "BIMI").
func (f *Fetcher) BIMI(ctx context.Context, domain string) Result {
	ctx, cancel := context.WithTimeout(ctx, 3*bimiTimeout)
	defer cancel()
	txts, err := f.dns().LookupTXT(ctx, "default._bimi."+domain)
	if err != nil {
		if IsNotFound(err) {
			return Result{Status: statusNone, Detail: "no BIMI record"}
		}
		return Result{Status: statusInvalid, Detail: "DNS: " + err.Error()}
	}
	rec, err := ParseBIMI(txts)
	if errors.Is(err, ErrNoRecord) {
		return Result{Status: statusNone, Detail: err.Error()}
	} else if err != nil {
		return Result{Status: statusInvalid, Detail: err.Error()}
	}
	dtxt, err := f.dns().LookupTXT(ctx, "_dmarc."+domain)
	if err != nil && !IsNotFound(err) {
		return Result{Status: statusInvalid, Detail: "DNS: " + err.Error()}
	}
	if !ParseDMARC(dtxt).Enforced() {
		return Result{Status: statusInvalid, Detail: "DMARC policy is not at enforcement"}
	}
	c := f.client(bimiTimeout, "")
	svg, _, err := get(ctx, c, rec.Logo, MaxSVGBytes)
	if err != nil {
		return Result{Status: statusInvalid, Detail: "logo: " + err.Error()}
	}
	pemData, _, err := get(ctx, c, rec.Evidence, maxEvidenceBytes)
	if err != nil {
		return Result{Status: statusInvalid, Detail: "certificate: " + err.Error()}
	}
	ev, err := ValidateEvidence(pemData, svg, domain, f.roots(), f.now())
	if err != nil {
		return Result{Status: statusInvalid, Detail: err.Error()}
	}
	pngData, err := RasterizeSVG(svg)
	if err != nil {
		return Result{Status: statusInvalid, Detail: err.Error()}
	}
	return Result{Status: statusOK, PNG: pngData, Verified: ev.Verified, Detail: ev.MarkType}
}

// Favicon fetches an organisational domain's website icon: the home page's icon links, then
// /apple-touch-icon.png, then /favicon.ico (sender-logos.md "Website icons").
func (f *Fetcher) Favicon(ctx context.Context, domain string) Result {
	site := "https://" + domain + "/"
	if f.SiteURL != nil {
		site = f.SiteURL(domain)
	}
	base, err := url.Parse(site)
	if err != nil {
		return Result{Status: statusInvalid, Detail: err.Error()}
	}
	c := f.client(iconTimeout, base.Hostname())
	var tries []string
	if page, ctype, err := get(ctx, c, base.String(), maxPageBytes); err == nil && (ctype == "" || strings.Contains(strings.ToLower(ctype), "html")) {
		tries = append(tries, IconLinks(page, base)...)
	}
	for _, p := range []string{"/apple-touch-icon.png", "/favicon.ico"} {
		if u, err := base.Parse(p); err == nil {
			tries = append(tries, u.String())
		}
	}
	seen := map[string]bool{}
	for _, u := range tries {
		if seen[u] || len(seen) >= 5 {
			continue
		}
		seen[u] = true
		data, _, err := get(ctx, c, u, maxIconBytes)
		if err != nil {
			continue
		}
		if out, err := DecodeIcon(data); err == nil {
			return Result{Status: statusOK, PNG: out, Detail: u}
		}
	}
	return Result{Status: statusNone, Detail: ErrNoIcon.Error()}
}
