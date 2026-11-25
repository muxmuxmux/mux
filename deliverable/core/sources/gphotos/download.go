package gphotos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"most/core/store"
)

// Downloading a part in the core (google-photos.md "In the app: download and read in one stream"):
// the body is piped straight into the archive reader, nothing is written to disk, and the cookies
// live only in this job's memory.

var (
	// ErrSignIn is an answer that needs the user to sign in again (a sign-in page, 401, 403).
	ErrSignIn = errors.New("Google asked to sign in again, or this export belongs to a different Google account; open the export in most and pick another account")
	// ErrExpired is a link Google no longer serves.
	ErrExpired = errors.New("The download link has expired; ask Takeout for a new export")
	errNoRange = errors.New("The server can't resume this download")
	errMetered = errors.New("metered network")
	errStop    = errors.New("reader stopped")
	errRestart = errors.New("restart")
)

// stallTimeout is how long a download may go without a byte before its connection is dropped and
// retried.
var stallTimeout = 2 * time.Minute

// DefaultBackoff is the wait before each retry of a broken connection.
var DefaultBackoff = []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second, 2 * time.Minute, 5 * time.Minute}

// Request is one part to download, as the in-app browser captured it.
type Request struct {
	URL string `json:"url"`
	// SourceURL is the part's own Takeout link; the core tries it once when URL, the captured final
	// download address, is refused or gone.
	SourceURL string `json:"source_url"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	ExportID  string `json:"export_id"`
	Index     int    `json:"index"`
	// Cookies are Cookie header values by the URL or host they were read for.
	Cookies   map[string]string `json:"cookies"`
	UserAgent string            `json:"user_agent"`
	// AuthUser is the Google account index the user confirmed (-1 or absent when unknown).
	AuthUser *int `json:"authuser,omitempty"`
	// Resume is the stream offset to resume from after a restart: the start of a zip entry, asked
	// for with a Range request. 0 reads the part from the start.
	Resume int64 `json:"-"`
}

// NetState is whether the phone is on a metered network, as the app reports it.
type NetState struct {
	mu      sync.Mutex
	metered bool
	changed chan struct{}
}

// Set records the network's state and wakes waiting downloads.
func (n *NetState) Set(metered bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.metered = metered
	if n.changed != nil {
		close(n.changed)
		n.changed = nil
	}
}

// Metered reports the network's state.
func (n *NetState) Metered() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.metered
}

// wait returns once the network is unmetered.
func (n *NetState) wait(ctx context.Context) error {
	for {
		n.mu.Lock()
		if !n.metered {
			n.mu.Unlock()
			return nil
		}
		if n.changed == nil {
			n.changed = make(chan struct{})
		}
		ch := n.changed
		n.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Downloader holds what a download needs besides the request.
type Downloader struct {
	Store     *store.Store
	Transport http.RoundTripper
	Net       *NetState
	// WifiOnly reports the Wi-Fi only setting.
	WifiOnly func() bool
	Backoff  []time.Duration
	Now      func() time.Time
	// Progress, when set, gets the part as it changes.
	Progress func(*Part)
}

func (d *Downloader) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// memJar is an in-memory cookie jar seeded with the browser's cookies.
type memJar struct {
	mu    sync.Mutex
	hosts map[string][]*http.Cookie
}

func newJar(seed map[string]string) *memJar {
	j := &memJar{hosts: map[string][]*http.Cookie{}}
	for where, header := range seed {
		host := where
		if u, err := url.Parse(where); err == nil && u.Host != "" {
			host = u.Hostname()
		}
		host = strings.TrimPrefix(strings.ToLower(host), ".")
		req := http.Request{Header: http.Header{"Cookie": {header}}}
		j.hosts[host] = append(j.hosts[host], req.Cookies()...)
	}
	return j
}

func (j *memJar) SetCookies(u *url.URL, cs []*http.Cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.hosts == nil {
		return
	}
	h := strings.ToLower(u.Hostname())
	for _, c := range cs {
		replaced := false
		for i, old := range j.hosts[h] {
			if old.Name == c.Name {
				j.hosts[h][i], replaced = &http.Cookie{Name: c.Name, Value: c.Value}, true
			}
		}
		if !replaced {
			j.hosts[h] = append(j.hosts[h], &http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
}

func (j *memJar) Cookies(u *url.URL) []*http.Cookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	h := strings.ToLower(u.Hostname())
	var out []*http.Cookie
	seen := map[string]bool{}
	for host, cs := range j.hosts {
		if h != host && !strings.HasSuffix(h, "."+host) {
			continue
		}
		for _, c := range cs {
			if !seen[c.Name] {
				seen[c.Name] = true
				out = append(out, c)
			}
		}
	}
	return out
}

// drop forgets every cookie.
func (j *memJar) drop() {
	j.mu.Lock()
	j.hosts = nil
	j.mu.Unlock()
}

// Download fetches one part and reads it as it arrives. A broken connection is retried with
// backoff, resuming with a Range request when the server offered byte ranges, else from the start.
func (d *Downloader) Download(ctx context.Context, req Request) (*Part, Counts, error) {
	jar := newJar(req.Cookies)
	defer jar.drop()
	req.Cookies = nil
	db := d.Store.DB
	name := partName(req)
	p, err := ensurePart(ctx, db, name, req.Size, OriginDownload, req.ExportID, req.Index, d.now().UnixMilli())
	if err != nil {
		return nil, Counts{}, err
	}
	backoff := d.Backoff
	if backoff == nil {
		backoff = DefaultBackoff
	}
	transport := d.Transport
	if transport == nil {
		transport = &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: time.Minute, TLSHandshakeTimeout: 30 * time.Second}
	}
	client := &http.Client{Jar: jar, Transport: transport}
	// The part's state is written even once the download is cancelled, so Stop leaves it "Stopped".
	saveCtx := context.WithoutCancel(ctx)
	save := func() {
		_ = setPart(saveCtx, db, p, d.now().UnixMilli())
		if d.Progress != nil {
			d.Progress(p)
		}
	}
	p.Attempts, p.Error = 0, ""
	fails := 0
	var counts Counts
	// After a restart a zip resumes from the start of the first entry whose photos were not yet
	// written; the counts so far carry on.
	start := req.Resume
	if start < 0 || (p.Size > 0 && start >= p.Size) {
		start = 0
	}
	baseSidecars, basePhotos := 0, 0
	if start > 0 {
		baseSidecars, basePhotos = p.Sidecars, p.Photos
	}
	for {
		if start == 0 {
			baseSidecars, basePhotos = 0, 0
		}
		p.State, p.Bytes, p.Sidecars, p.Photos = StateReading, start, baseSidecars, basePhotos
		save()
		pr, pw := io.Pipe()
		r := &reader{w: NewWriter(d.Store, d.Now), ctx: ctx}
		// The resume point is the zip entry being read when a batch was written: everything before
		// it is in the index. Both callbacks run on the reading goroutine.
		base, boundary := start, start
		r.onBatch = func(c Counts) {
			p.Sidecars, p.Photos = baseSidecars+c.Sidecars, basePhotos+c.New+c.Updated
			setResume(saveCtx, db, p.ID, boundary)
			save()
		}
		visitor := r.visitor()
		visitor.Boundary = func(off int64) { boundary = base + off }
		parsed := make(chan error, 1)
		go func() {
			err := ReadStream(pr, visitor)
			if err == nil {
				err = r.flush()
			} else {
				_ = r.flush()
			}
			pr.CloseWithError(errStop)
			parsed <- err
		}()
		offset := start
		rangeOK := false
		var fetchErr error
		for {
			if d.WifiOnly != nil && d.WifiOnly() && d.Net != nil && d.Net.Metered() {
				p.State, p.Error = StateWaiting, "Waiting for Wi-Fi"
				save()
				if err := d.Net.wait(ctx); err != nil {
					fetchErr = err
					break
				}
				p.State, p.Error = StateReading, ""
				save()
			}
			err := d.fetch(ctx, client, req, offset, &rangeOK, pw, func(n int64) {
				offset += n
				p.Bytes = offset
			}, func(size int64) {
				// The browser may not know the size; the server's length gives the progress.
				if p.Size <= 0 {
					if _, err := db.ExecContext(ctx, `UPDATE OR IGNORE most_gphotos_part SET size = ? WHERE id = ?`, size, p.ID); err == nil {
						p.Size = size
					}
				}
			})
			if err == nil || errors.Is(err, errStop) {
				break
			}
			if errors.Is(err, errMetered) {
				if !rangeOK {
					fetchErr = errRestart
					break
				}
				continue
			}
			if (errors.Is(err, ErrSignIn) || errors.Is(err, ErrExpired)) && offset == start && req.SourceURL != "" && req.SourceURL != req.URL {
				// The captured address no longer works: the part's own link, with the same cookies.
				req.URL, req.SourceURL = req.SourceURL, ""
				continue
			}
			if errors.Is(err, ErrSignIn) || errors.Is(err, ErrExpired) || ctx.Err() != nil {
				if ctx.Err() != nil {
					err = ctx.Err()
				}
				fetchErr = err
				break
			}
			fails++
			p.Attempts = fails
			if fails > len(backoff) {
				fetchErr = err
				break
			}
			if !rangeOK || errors.Is(err, errNoRange) {
				fetchErr = errRestart
				break
			}
			p.State, p.Error = StateWaiting, "Connection lost; retrying"
			save()
			if !sleep(ctx, backoff[fails-1]) {
				fetchErr = ctx.Err()
				break
			}
		}
		if fetchErr != nil {
			pw.CloseWithError(fetchErr)
		} else {
			pw.Close()
		}
		perr := <-parsed
		counts.add(r.counts)
		if errors.Is(fetchErr, errRestart) {
			// Reading again from the start is safe: the index is idempotent.
			start = 0
			setResume(saveCtx, db, p.ID, 0)
			p.State, p.Error = StateWaiting, "Connection lost; starting the part again"
			save()
			if fails > 0 && fails <= len(backoff) && !sleep(ctx, backoff[fails-1]) {
				finish(p, r.counts, ctx.Err(), d.now().UnixMilli())
				save()
				return p, counts, ctx.Err()
			}
			continue
		}
		err := fetchErr
		if err == nil {
			err = perr
		}
		if err == nil {
			err = r.w.PairCut(ctx)
		}
		finish(p, r.counts, err, d.now().UnixMilli())
		p.Sidecars, p.Photos = baseSidecars+p.Sidecars, basePhotos+p.Photos
		if errors.Is(err, ErrSignIn) {
			p.State = StateSignIn
		}
		if p.State == StateDone || p.State == StateFailed || p.State == StateSignIn {
			setResume(saveCtx, db, p.ID, 0)
		}
		save()
		return p, counts, err
	}
}

// fetch requests the part from offset and copies the body into w. It reports errStop when the
// reader stopped taking bytes (it finished or failed), and errMetered when the network became
// metered with Wi-Fi only on.
func (d *Downloader) fetch(ctx context.Context, client *http.Client, req Request, offset int64, rangeOK *bool, w io.Writer, read func(int64), sized func(int64)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stall := time.AfterFunc(stallTimeout, cancel)
	defer stall.Stop()
	hr, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return ErrExpired
	}
	if req.UserAgent != "" {
		hr.Header.Set("User-Agent", req.UserAgent)
	}
	if offset > 0 {
		hr.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
	}
	resp, err := client.Do(hr)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return ErrSignIn
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return ErrExpired
	case offset > 0 && resp.StatusCode != http.StatusPartialContent:
		return errNoRange
	case offset == 0 && resp.StatusCode != http.StatusOK:
		return fmt.Errorf("download answered %d", resp.StatusCode)
	}
	if ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); ct == "text/html" {
		return ErrSignIn
	}
	if offset > 0 {
		if !strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes "+strconv.FormatInt(offset, 10)+"-") {
			return errNoRange
		}
		// A part resumed after a restart learns here that the server serves ranges.
		*rangeOK = true
	} else {
		*rangeOK = resp.Header.Get("Accept-Ranges") == "bytes"
		if sized != nil && resp.ContentLength > 0 {
			sized(resp.ContentLength)
		}
	}
	buf := make([]byte, 64<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		stall.Reset(stallTimeout)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return errStop
			}
			read(int64(n))
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
		if d.WifiOnly != nil && d.WifiOnly() && d.Net != nil && d.Net.Metered() {
			return errMetered
		}
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
