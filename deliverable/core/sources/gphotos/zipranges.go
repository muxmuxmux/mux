package gphotos

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"mime"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Reading only a .zip part's sidecars with HTTP Range requests (google-photos.md "Only the
// sidecars"): the central directory at the end of the part lists every entry and where it starts,
// so only the JSON sidecars, a few KB each, are fetched, not the photos and videos around them. A
// part whose server does not serve ranges, or whose layout is not understood, is streamed in full
// instead.

const (
	// rangeGap merges two sidecars into one request when less than this lies between them.
	rangeGap = 64 << 10
	// rangeGroupMax caps one merged request.
	rangeGroupMax = 4 << 20
	// rangeWorkers is how many requests run at once.
	rangeWorkers = 3
	// rangeWindow is how many merged requests may be fetched ahead of the reader.
	rangeWindow = 8
	// maxCentral caps the central directory read into memory.
	maxCentral = 128 << 20
	// localSlack covers a local header's extra field, which the central directory does not give.
	localSlack      = 256
	sigZip64Locator = 0x07064b50
)

// errNoRanges is a part that cannot be read by ranges: it is streamed instead.
var errNoRanges = errors.New("ranges unsupported")

// zipEntry is one central directory record.
type zipEntry struct {
	name   string
	flags  uint16
	method uint16
	crc    uint32
	csize  int64
	usize  int64
	off    int64
}

func (e zipEntry) dir() bool { return strings.HasSuffix(e.name, "/") }

// wanted is a sidecar to fetch: a JSON entry small enough to be one.
func (e zipEntry) wanted() bool { return !e.dir() && IsJSON(e.name) && e.usize <= maxSidecar }

// rangeClient fetches byte ranges of one part with the browser's cookies and user agent.
type rangeClient struct {
	client *http.Client
	req    Request
	net    *NetState
	// mu guards req.URL, which moves to the part's own link once the captured address is refused.
	mu sync.Mutex
	// switched is called once that happens, so the caller's request follows.
	switched func()
	// backoff is the wait before each retry of a failed request.
	backoff []time.Duration
	// fetched counts the body bytes received, for the log.
	fetched atomic.Int64
}

// get fetches n bytes at off and gives the part's total size from Content-Range. A broken
// connection or a server error is retried with backoff.
func (rc *rangeClient) get(ctx context.Context, off, n int64) ([]byte, int64, error) {
	for attempt := 0; ; attempt++ {
		data, total, err := rc.getOnce(ctx, off, n)
		if (errors.Is(err, ErrSignIn) || errors.Is(err, ErrExpired)) && rc.useSourceLink() {
			// The captured address expired (a long part, a restart): the part's own Takeout link,
			// with the same cookies, redirects to a fresh one.
			attempt--
			continue
		}
		if err == nil || ctx.Err() != nil || errors.Is(err, ErrSignIn) || errors.Is(err, ErrExpired) || errors.Is(err, errNoRanges) {
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			return data, total, err
		}
		if attempt >= len(rc.backoff) || !sleep(ctx, rc.backoff[attempt]) {
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			return nil, 0, err
		}
	}
}

func (rc *rangeClient) getOnce(ctx context.Context, off, n int64) ([]byte, int64, error) {
	// The same idle watchdog as a stream: no byte for stallTimeout, or another network, drops the
	// request, which is retried.
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stall := time.AfterFunc(stallTimeout, func() { cancel(errStalled) })
	defer stall.Stop()
	if rc.net != nil {
		moved := rc.net.Moved()
		go func() {
			select {
			case <-moved:
				cancel(errNetChanged)
			case <-ctx.Done():
			}
		}()
	}
	why := func(err error) error {
		if c := context.Cause(ctx); c != nil && (errors.Is(c, errStalled) || errors.Is(c, errNetChanged)) {
			return c
		}
		return err
	}
	rc.mu.Lock()
	target := rc.req.URL
	rc.mu.Unlock()
	hr, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, 0, ErrExpired
	}
	if rc.req.UserAgent != "" {
		hr.Header.Set("User-Agent", rc.req.UserAgent)
	}
	hr.Header.Set("Range", "bytes="+strconv.FormatInt(off, 10)+"-"+strconv.FormatInt(off+n-1, 10))
	resp, err := rc.client.Do(hr)
	if err != nil {
		return nil, 0, why(err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, 0, ErrSignIn
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return nil, 0, ErrExpired
	case resp.StatusCode >= 500:
		return nil, 0, fmt.Errorf("download answered %d", resp.StatusCode)
	}
	if ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); ct == "text/html" {
		return nil, 0, ErrSignIn
	}
	if resp.StatusCode != http.StatusPartialContent {
		// A 200 would send the whole part: it is closed unread and the part is streamed instead.
		return nil, 0, errNoRanges
	}
	first, last, total, ok := contentRange(resp.Header.Get("Content-Range"))
	if !ok || first != off || last != off+n-1 || total <= 0 {
		return nil, 0, errNoRanges
	}
	buf := make([]byte, n)
	got := 0
	for got < len(buf) {
		k, err := resp.Body.Read(buf[got:min(len(buf), got+64<<10)])
		got += k
		rc.fetched.Add(int64(k))
		stall.Reset(stallTimeout)
		if err != nil {
			if err == io.EOF && got == len(buf) {
				break
			}
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return nil, 0, why(err)
		}
	}
	return buf, total, nil
}

// useSourceLink moves to the part's own Takeout link, once; false when there is none or it is in
// use already.
func (rc *rangeClient) useSourceLink() bool {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.req.SourceURL == "" || rc.req.SourceURL == rc.req.URL {
		return false
	}
	rc.req.URL, rc.req.SourceURL = rc.req.SourceURL, ""
	if rc.switched != nil {
		rc.switched()
	}
	return true
}

// contentRange parses "bytes first-last/total".
func contentRange(h string) (first, last, total int64, ok bool) {
	rest, found := strings.CutPrefix(h, "bytes ")
	if !found {
		return 0, 0, 0, false
	}
	span, size, found := strings.Cut(rest, "/")
	if !found {
		return 0, 0, 0, false
	}
	a, b, found := strings.Cut(span, "-")
	if !found {
		return 0, 0, 0, false
	}
	var err1, err2, err3 error
	first, err1 = strconv.ParseInt(a, 10, 64)
	last, err2 = strconv.ParseInt(b, 10, 64)
	total, err3 = strconv.ParseInt(size, 10, 64)
	return first, last, total, err1 == nil && err2 == nil && err3 == nil
}

// readCentral reads a zip's central directory by ranges: the end record at the tail, the ZIP64
// end record when the part needs one (parts over 4 GB do), then the directory itself.
func readCentral(ctx context.Context, rc *rangeClient, size int64) ([]zipEntry, error) {
	tailLen := min(size, 22+65535+20)
	tail, _, err := rc.get(ctx, size-tailLen, tailLen)
	if err != nil {
		return nil, err
	}
	end := -1
	for i := len(tail) - 22; i >= 0; i-- {
		if binary.LittleEndian.Uint32(tail[i:]) == sigEnd && i+22+int(binary.LittleEndian.Uint16(tail[i+20:])) == len(tail) {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, fmt.Errorf("%w: no end record", errNoRanges)
	}
	rec := tail[end:]
	if binary.LittleEndian.Uint16(rec[4:]) != 0 || binary.LittleEndian.Uint16(rec[6:]) != 0 {
		return nil, fmt.Errorf("%w: a multi-disk zip", errNoRanges)
	}
	count := int64(binary.LittleEndian.Uint16(rec[10:]))
	cdSize := int64(binary.LittleEndian.Uint32(rec[12:]))
	cdOff := int64(binary.LittleEndian.Uint32(rec[16:]))
	if loc := end - 20; loc >= 0 && binary.LittleEndian.Uint32(tail[loc:]) == sigZip64Locator {
		at := int64(binary.LittleEndian.Uint64(tail[loc+8:]))
		if at < 0 || at+56 > size {
			return nil, fmt.Errorf("%w: a bad ZIP64 locator", errNoRanges)
		}
		var r64 []byte
		if base := size - tailLen; at >= base && at+56 <= size {
			r64 = tail[at-base : at-base+56]
		} else if r64, _, err = rc.get(ctx, at, 56); err != nil {
			return nil, err
		}
		if binary.LittleEndian.Uint32(r64) != sigZip64End {
			return nil, fmt.Errorf("%w: a bad ZIP64 end record", errNoRanges)
		}
		count = int64(binary.LittleEndian.Uint64(r64[32:]))
		cdSize = int64(binary.LittleEndian.Uint64(r64[40:]))
		cdOff = int64(binary.LittleEndian.Uint64(r64[48:]))
	}
	if cdOff < 0 || cdSize <= 0 || cdOff+cdSize > size || cdSize > maxCentral || count <= 0 || count > cdSize/46 {
		return nil, fmt.Errorf("%w: an unexpected central directory", errNoRanges)
	}
	cd, _, err := rc.get(ctx, cdOff, cdSize)
	if err != nil {
		return nil, err
	}
	entries, err := parseCentral(cd, count)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.off < 0 || e.off >= cdOff {
			return nil, fmt.Errorf("%w: an entry outside the part", errNoRanges)
		}
	}
	return entries, nil
}

// parseCentral reads count central directory records, with their ZIP64 sizes and offsets.
func parseCentral(cd []byte, count int64) ([]zipEntry, error) {
	out := make([]zipEntry, 0, count)
	for i := int64(0); i < count; i++ {
		if len(cd) < 46 || binary.LittleEndian.Uint32(cd) != sigCentral {
			return nil, fmt.Errorf("%w: a bad central record", errNoRanges)
		}
		nameLen := int(binary.LittleEndian.Uint16(cd[28:]))
		extraLen := int(binary.LittleEndian.Uint16(cd[30:]))
		commentLen := int(binary.LittleEndian.Uint16(cd[32:]))
		if len(cd) < 46+nameLen+extraLen+commentLen {
			return nil, fmt.Errorf("%w: a short central record", errNoRanges)
		}
		e := zipEntry{
			name:   string(cd[46 : 46+nameLen]),
			flags:  binary.LittleEndian.Uint16(cd[8:]),
			method: binary.LittleEndian.Uint16(cd[10:]),
			crc:    binary.LittleEndian.Uint32(cd[16:]),
			csize:  int64(binary.LittleEndian.Uint32(cd[20:])),
			usize:  int64(binary.LittleEndian.Uint32(cd[24:])),
			off:    int64(binary.LittleEndian.Uint32(cd[42:])),
		}
		if e.csize == 0xffffffff || e.usize == 0xffffffff || e.off == 0xffffffff {
			if !zip64Central(cd[46+nameLen:46+nameLen+extraLen], &e) {
				return nil, fmt.Errorf("%w: a missing ZIP64 field", errNoRanges)
			}
		}
		out = append(out, e)
		cd = cd[46+nameLen+extraLen+commentLen:]
	}
	return out, nil
}

// zip64Central fills a record's 0xffffffff fields from its ZIP64 extra field, in the order the
// format gives them: uncompressed size, compressed size, offset.
func zip64Central(extra []byte, e *zipEntry) bool {
	for len(extra) >= 4 {
		id := binary.LittleEndian.Uint16(extra)
		n := int(binary.LittleEndian.Uint16(extra[2:]))
		extra = extra[4:]
		if n > len(extra) {
			return false
		}
		if id != 0x0001 {
			extra = extra[n:]
			continue
		}
		f := extra[:n]
		for _, v := range []*int64{&e.usize, &e.csize, &e.off} {
			if *v != 0xffffffff {
				continue
			}
			if len(f) < 8 {
				return false
			}
			*v, f = int64(binary.LittleEndian.Uint64(f)), f[8:]
		}
		return true
	}
	return false
}

// rangeGroup is one request covering one or more nearby sidecars.
type rangeGroup struct{ start, end int64 }

// planRanges merges the sidecars' spans into requests: two sidecars less than rangeGap apart share
// one, up to rangeGroupMax. entries are in offset order; each span ends at the next entry's start
// or covers the header, a slack for its extra field and the data.
func planRanges(entries []zipEntry, from, size int64) (groups []rangeGroup, groupOf map[int]int) {
	groupOf = map[int]int{}
	for i, e := range entries {
		if !e.wanted() || e.off < from {
			continue
		}
		end := e.off + 30 + int64(len(e.name)) + localSlack + e.csize
		if i+1 < len(entries) && entries[i+1].off > e.off {
			end = min(end, entries[i+1].off)
		}
		end = min(end, size)
		if n := len(groups); n > 0 && e.off-groups[n-1].end < rangeGap && end-groups[n-1].start <= rangeGroupMax {
			groups[n-1].end = max(groups[n-1].end, end)
		} else {
			groups = append(groups, rangeGroup{e.off, end})
		}
		groupOf[i] = len(groups) - 1
	}
	return groups, groupOf
}

// sidecarData reads one entry's bytes out of its group's, fetching the rest when its local extra
// field was longer than planned, and inflates and checks them.
func sidecarData(ctx context.Context, rc *rangeClient, e zipEntry, g rangeGroup, buf []byte) ([]byte, error) {
	at := e.off - g.start
	if at < 0 || at+30 > int64(len(buf)) || binary.LittleEndian.Uint32(buf[at:]) != sigLocal {
		return nil, fmt.Errorf("%w: a bad local header", errNoRanges)
	}
	head := 30 + int64(binary.LittleEndian.Uint16(buf[at+26:])) + int64(binary.LittleEndian.Uint16(buf[at+28:]))
	var raw []byte
	if at+head+e.csize <= int64(len(buf)) {
		raw = buf[at+head : at+head+e.csize]
	} else {
		var err error
		if raw, _, err = rc.get(ctx, e.off+head, e.csize); err != nil {
			return nil, err
		}
	}
	var data []byte
	switch e.method {
	case 0:
		data = raw
	case 8:
		fr := flate.NewReader(bytes.NewReader(raw))
		var err error
		data, err = io.ReadAll(io.LimitReader(fr, maxSidecar+1))
		fr.Close()
		if err != nil {
			return nil, fmt.Errorf("%w: %v", errNoRanges, err)
		}
	default:
		return nil, fmt.Errorf("%w: method %d", errNoRanges, e.method)
	}
	if crc32.ChecksumIEEE(data) != e.crc {
		return nil, fmt.Errorf("%w: a sidecar's checksum differs", errNoRanges)
	}
	return data, nil
}

// readByRanges reads a zip part's sidecars by Range, from the entry at start on. handled is false
// when the part is to be streamed instead: the server serves no ranges, the part is not a zip,
// its layout is not understood or an entry is encrypted; what was written by then stays, with its
// resume point stored. The reader is returned for its counts either way.
func (d *Downloader) readByRanges(ctx context.Context, rc *rangeClient, p *Part, start int64, baseSidecars, basePhotos int,
	save func(), saveCtx context.Context) (r *reader, handled bool, err error) {
	db := d.Store.DB
	// Precision mode falls back to the stream only when it cannot work: the server does not serve
	// ranges, the part is not a zip, or its layout is not understood. The log says which.
	fallback := func(reason string, err error) (*reader, bool, error) {
		fields := map[string]int64{"offset": start, "fetched": rc.fetched.Load()}
		d.noteReason("precision_fallback", p.ID, reason, errKind(err), fields)
		return r, false, nil
	}
	// A part named as a tgz has no directory to read: it is streamed at once.
	if lower := strings.ToLower(p.Name); strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".tar.gz") {
		return fallback("tgz", nil)
	}
	if d.WifiOnly != nil && d.WifiOnly() && d.Net != nil && d.Net.Metered() {
		p.State, p.Error = StateWaiting, "Waiting for Wi-Fi"
		save()
		if err := d.Net.wait(ctx); err != nil {
			return nil, true, err
		}
		p.State, p.Error = StateReading, ""
		save()
	}
	head, size, err := rc.get(ctx, 0, 4)
	switch {
	case ctx.Err() != nil:
		return nil, true, ctx.Err()
	case errors.Is(err, ErrSignIn) || errors.Is(err, ErrExpired):
		// Refused even through the part's own link: a new sign-in, as a stream would need.
		return nil, true, err
	case errors.Is(err, errNoRanges):
		return fallback("no_ranges", err)
	case err != nil:
		// The network, after the retries: the part waits and is tried again, still in precision.
		return nil, true, err
	case Sniff(head) == FormatTgz:
		return fallback("tgz", nil)
	case Sniff(head) != FormatZip:
		return fallback("not_zip", nil)
	}
	if p.Size <= 0 {
		if _, err := db.ExecContext(ctx, `UPDATE OR IGNORE most_gphotos_part SET size = ? WHERE id = ?`, size, p.ID); err == nil {
			p.Size = size
		}
	}
	entries, err := readCentral(ctx, rc, size)
	switch {
	case ctx.Err() != nil:
		return nil, true, ctx.Err()
	case errors.Is(err, ErrSignIn) || errors.Is(err, ErrExpired):
		return nil, true, err
	case errors.Is(err, errNoRanges):
		return fallback("layout", err)
	case err != nil:
		return nil, true, err
	}
	for _, e := range entries {
		if e.wanted() && (e.flags&1 != 0 || (e.method != 0 && e.method != 8)) {
			return fallback("encrypted_or_method", nil)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].off < entries[j].off })
	groups, groupOf := planRanges(entries, start, size)
	wanted := len(groupOf)
	// The part's progress in precision mode: its sidecars read of all it holds.
	p.SidecarsTotal = 0
	for _, e := range entries {
		if e.wanted() {
			p.SidecarsTotal++
		}
	}
	d.noteFields("precision_start", p.ID, map[string]int64{"offset": start, "size": size, "entries": int64(len(entries)),
		"sidecars": int64(wanted), "requests": int64(len(groups)), "fetched": rc.fetched.Load()})

	r = &reader{w: NewWriter(d.Store, d.Now), ctx: ctx}
	boundary := start
	r.onBatch = func(c Counts) {
		p.Sidecars, p.Photos = baseSidecars+c.Sidecars, basePhotos+c.New+c.Updated
		p.Fetched = rc.fetched.Load()
		setResume(saveCtx, db, p.ID, boundary)
		save()
	}
	visitor := r.visitor()
	p.State, p.Bytes, p.Sidecars, p.Photos, p.Mode = StateReading, start, baseSidecars, basePhotos, ModeRanges
	save()

	// The groups are fetched a few at a time, ahead of the reader, which takes them in order.
	type result struct {
		data []byte
		err  error
	}
	fctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make([]chan result, len(groups))
	for i := range results {
		results[i] = make(chan result, 1)
	}
	window := make(chan struct{}, rangeWindow)
	go func() {
		sem := make(chan struct{}, rangeWorkers)
		for i, g := range groups {
			select {
			case window <- struct{}{}:
			case <-fctx.Done():
				return
			}
			if d.WifiOnly != nil && d.WifiOnly() && d.Net != nil && d.Net.Metered() {
				if d.Net.wait(fctx) != nil {
					return
				}
			}
			sem <- struct{}{}
			go func(i int, g rangeGroup) {
				defer func() { <-sem }()
				data, _, err := rc.get(fctx, g.start, g.end-g.start)
				results[i] <- result{data, err}
			}(i, g)
		}
	}()

	cur, curData := -1, []byte(nil)
	fail := func(err error) (*reader, bool, error) {
		cancel()
		if ctx.Err() != nil {
			return r, true, ctx.Err()
		}
		if errors.Is(err, errNoRanges) {
			return fallback("mid_part", err)
		}
		// A sign-in, or the network after the retries: the part ends here, its offset stored, and
		// carries on in precision mode when it runs again.
		return r, true, err
	}
	for i, e := range entries {
		if e.off < start || e.dir() {
			continue
		}
		boundary = e.off
		p.Bytes = e.off
		if !e.wanted() {
			if visitor.Media != nil {
				visitor.Media(e.name, e.usize)
			}
			continue
		}
		gi := groupOf[i]
		if gi != cur {
			if d.WifiOnly != nil && d.WifiOnly() && d.Net != nil && d.Net.Metered() {
				p.State, p.Error = StateWaiting, "Waiting for Wi-Fi"
				save()
				if err := d.Net.wait(ctx); err != nil {
					return fail(err)
				}
				p.State, p.Error = StateReading, ""
				save()
			}
			var res result
			select {
			case res = <-results[gi]:
			case <-ctx.Done():
				return fail(ctx.Err())
			}
			if cur >= 0 {
				<-window
			}
			if res.err != nil {
				return fail(res.err)
			}
			cur, curData = gi, res.data
		}
		data, err := sidecarData(ctx, rc, e, groups[gi], curData)
		if err != nil {
			return fail(err)
		}
		// A batch written while this sidecar is read includes it: a restart starts at the next entry.
		if i+1 < len(entries) {
			boundary = entries[i+1].off
		}
		if err = visit(visitor, e.name, e.usize, bytes.NewReader(data)); err != nil {
			// An error of the index, not of the part's bytes: it ends the part.
			cancel()
			return r, true, err
		}
	}
	boundary = size
	p.Fetched = rc.fetched.Load()
	if err := r.flush(); err != nil {
		return r, true, err
	}
	return r, true, nil
}
