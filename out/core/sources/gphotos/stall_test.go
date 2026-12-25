package gphotos

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A connection that goes quiet or away mid-part (google-photos.md "Resuming"): a phone waking on
// another network leaves the download's connection half-open. The idle watchdog drops it and the
// part resumes by Range; a change of network does the same at once.

// quietServer serves a part with Range; its first answer sends half the body and then nothing,
// keeping the connection open, until the client gives up.
type quietServer struct {
	data   []byte
	hang   atomic.Bool
	ranges []string
	mu     sync.Mutex
	// sent is closed once the first answer has sent its half.
	sent chan struct{}
	once sync.Once
	// expireAt, when set, makes the captured address answer 403 from that request on.
	expireAt int32
	hits     atomic.Int32
}

func (q *quietServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n := q.hits.Add(1)
	if c, err := r.Cookie("SID"); err != nil || c.Value != "s3cret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if q.expireAt > 0 && n >= q.expireAt && strings.HasPrefix(r.URL.Path, "/final") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	start := 0
	if rg := r.Header.Get("Range"); rg != "" {
		q.mu.Lock()
		q.ranges = append(q.ranges, rg)
		q.mu.Unlock()
		start, _ = strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(q.data)-1, len(q.data)))
		w.Header().Set("Content-Length", strconv.Itoa(len(q.data)-start))
		w.Header().Set("Accept-Ranges", "bytes")
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.Header().Set("Content-Length", strconv.Itoa(len(q.data)))
		w.Header().Set("Accept-Ranges", "bytes")
		w.WriteHeader(http.StatusOK)
	}
	if q.hang.Swap(false) {
		_, _ = w.Write(q.data[start : start+(len(q.data)-start)/2])
		w.(http.Flusher).Flush()
		q.once.Do(func() { close(q.sent) })
		<-r.Context().Done() // quiet, connection open
		return
	}
	_, _ = w.Write(q.data[start:])
}

func (q *quietServer) rangeHeaders() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]string(nil), q.ranges...)
}

func withStall(t *testing.T, d time.Duration) {
	old := stallTimeout
	stallTimeout = d
	t.Cleanup(func() { stallTimeout = old })
}

// TestQuietConnectionResumes: a body that stops mid-way without closing is dropped after the idle
// timeout and the part resumes by Range from where it stopped, logging the stall and the retry.
func TestQuietConnectionResumes(t *testing.T) {
	withStall(t, 300*time.Millisecond)
	q := &quietServer{data: bigLibrary(t), sent: make(chan struct{})}
	q.hang.Store(true)
	srv := httptest.NewServer(q)
	defer srv.Close()
	d, _ := newDownloader(t)
	var mu sync.Mutex
	var events []string
	d.Note = func(event string, partID int64, fields map[string]int64) {
		if event == "heartbeat" || strings.HasPrefix(event, "resume") || strings.HasPrefix(event, "precision") {
			return
		}
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
	}
	began := time.Now()
	p, _, err := d.Download(context.Background(), request(srv.URL, "takeout-q-001.tgz"))
	if err != nil || p.State != StateDone {
		t.Fatalf("%+v %v", p, err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("resumed after %v", took)
	}
	rs := q.rangeHeaders()
	if len(rs) != 1 || rs[0] == "bytes=0-" {
		t.Errorf("ranges %v", rs)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(events, ",") != "stalled,retry" {
		t.Errorf("events %v", events)
	}
	if n := photoRows(t, d); n != 4 {
		t.Errorf("%d photo rows", n)
	}
}

// TestDroppedConnectionResumes: a connection that drops mid-body resumes by Range.
func TestDroppedConnectionResumes(t *testing.T) {
	f := &fakeServer{data: bigLibrary(t), ranges: true}
	f.cuts.Store(1)
	srv := httptest.NewServer(f)
	defer srv.Close()
	d, _ := newDownloader(t)
	p, _, err := d.Download(context.Background(), request(srv.URL, "takeout-c-001.tgz"))
	if err != nil || p.State != StateDone || f.ranged.Load() != 1 {
		t.Fatalf("%+v %v ranged %d", p, err, f.ranged.Load())
	}
}

// TestNetworkChangeResumes: a change of network drops the open connection at once, without waiting
// for the idle timeout, and the part resumes by Range on the new network.
func TestNetworkChangeResumes(t *testing.T) {
	withStall(t, time.Hour)
	q := &quietServer{data: bigLibrary(t), sent: make(chan struct{})}
	q.hang.Store(true)
	srv := httptest.NewServer(q)
	defer srv.Close()
	d, net := newDownloader(t)
	net.SetNetwork(false, "wifi-1")
	go func() {
		<-q.sent
		time.Sleep(200 * time.Millisecond) // the half has arrived
		net.SetNetwork(false, "wifi-2")
	}()
	done := make(chan struct{})
	var p *Part
	var err error
	go func() {
		p, _, err = d.Download(context.Background(), request(srv.URL, "takeout-n-001.tgz"))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the download did not follow the network change")
	}
	if err != nil || p.State != StateDone || len(q.rangeHeaders()) != 1 {
		t.Fatalf("%+v %v ranges %v", p, err, q.rangeHeaders())
	}
}

// TestExpiredAddressMidPart: the captured download address stops working during a long part (or
// across a restart); the retry goes through the part's own Takeout link, with the Range so far:
// the quiet first answer, the captured address refused, then the own link with its Range.
func TestExpiredAddressMidPart(t *testing.T) {
	withStall(t, 300*time.Millisecond)
	q := &quietServer{data: bigLibrary(t), sent: make(chan struct{}), expireAt: 2}
	q.hang.Store(true)
	srv := httptest.NewServer(q)
	defer srv.Close()
	d, _ := newDownloader(t)
	req := request(srv.URL+"/final/0", "takeout-e-001.tgz")
	req.SourceURL = srv.URL + "/takeout/download?j=job&i=0"
	req.Cookies = map[string]string{srv.URL: "SID=s3cret"}
	p, _, err := d.Download(context.Background(), req)
	if err != nil || p.State != StateDone {
		t.Fatalf("%+v %v", p, err)
	}
	rs := q.rangeHeaders()
	if len(rs) != 1 || rs[0] == "bytes=0-" || q.hits.Load() != 3 {
		t.Errorf("ranges %v", rs)
	}
}

// TestHeartbeat: while a part streams (through a long video, with no sidecar to count), its byte
// count is written and logged every heartbeat, and a resumed request logs its answer.
func TestHeartbeat(t *testing.T) {
	old := heartbeat
	heartbeat = 50 * time.Millisecond
	t.Cleanup(func() { heartbeat = old })
	f := &fakeServer{data: bigLibrary(t), ranges: true}
	f.cuts.Store(1)
	f.delay.Store(int64(10 * time.Millisecond))
	srv := httptest.NewServer(f)
	defer srv.Close()
	d, _ := newDownloader(t)
	var mu sync.Mutex
	seen := map[string]map[string]int64{}
	d.Note = func(event string, partID int64, fields map[string]int64) {
		mu.Lock()
		seen[event] = fields
		mu.Unlock()
	}
	p, _, err := d.Download(context.Background(), request(srv.URL, "takeout-h-001.tgz"))
	if err != nil || p.State != StateDone {
		t.Fatalf("%+v %v", p, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if hb := seen["heartbeat"]; hb == nil || hb["offset"] <= 0 {
		t.Errorf("heartbeat %v", hb)
	}
	if r := seen["resume"]; r == nil || r["status"] != 206 || r["range_first"] != r["offset"] || r["range_total"] != int64(len(f.data)) {
		t.Errorf("resume %v", r)
	}
}

// TestHandOverResumesStoppedPart: Stop deletes the export's sign-in but not its parts' resume
// offsets, so a part stopped half-way and handed over again after a new sign-in carries on from
// where it stopped; a part read to its end starts nothing again.
func TestHandOverResumesStoppedPart(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	req := Request{Name: "takeout-s-011.zip", Size: 50 << 30, ExportID: "fake-export", Index: 10}
	p, err := QueuePart(ctx, st, req, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	setResume(ctx, st.DB, p.ID, 7<<30)
	if err = DeleteTakeout(ctx, st, "fake-export"); err != nil {
		t.Fatal(err)
	}
	if got := HandOverResume(ctx, st, req); got != 7<<30 {
		t.Errorf("resume %d", got)
	}
	// The browser may not know the size.
	if got := HandOverResume(ctx, st, Request{Name: req.Name, ExportID: "fake-export", Index: 10}); got != 7<<30 {
		t.Errorf("resume without a size %d", got)
	}
	if _, err = st.DB.Exec(`UPDATE most_gphotos_part SET state = ? WHERE id = ?`, StateDone, p.ID); err != nil {
		t.Fatal(err)
	}
	if got := HandOverResume(ctx, st, req); got != 0 {
		t.Errorf("a part read to its end resumes at %d", got)
	}
}

// TestTgzRestartTip: a .tgz part cut where the server cannot resume starts again from byte 0, and
// asks once for the hint to choose .zip.
func TestTgzRestartTip(t *testing.T) {
	f := &fakeServer{data: bigLibrary(t), ranges: false}
	f.cuts.Store(1)
	srv := httptest.NewServer(f)
	defer srv.Close()
	d, _ := newDownloader(t)
	if p, _, err := d.Download(context.Background(), request(srv.URL, "takeout-t-001.tgz")); err != nil || p.State != StateDone {
		t.Fatalf("%+v %v", p, err)
	}
	if n := count(t, d.Store, `SELECT COUNT(*) FROM most_pref WHERE scope = 'gphotos' AND key = ? AND value = 'show'`, TgzTipKey); n != 1 {
		t.Errorf("tip %d", n)
	}
	// Closed, it stays closed.
	if _, err := d.Store.DB.Exec(`UPDATE most_pref SET value = 'dismissed' WHERE scope = 'gphotos' AND key = ?`, TgzTipKey); err != nil {
		t.Fatal(err)
	}
	noteTgzRestart(context.Background(), d.Store.DB)
	if n := count(t, d.Store, `SELECT COUNT(*) FROM most_pref WHERE scope = 'gphotos' AND key = ? AND value = 'show'`, TgzTipKey); n != 0 {
		t.Error("the tip came back")
	}
}

// TestClearSignIn: once a download of the export reads sidecars, its leftover "needs sign-in"
// parts wait as stopped and its automatic start counts as started.
func TestClearSignIn(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	p, err := QueuePart(ctx, st, Request{Name: "takeout-c-017.zip", Size: 1 << 30, ExportID: "fake-export", Index: 16}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err = PauseForSignIn(ctx, st, "fake-export", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err = st.DB.Exec(`INSERT INTO most_pref (scope, key, value, updated_ts) VALUES ('gphotos', ?, 'sign_in', 0)`, AutoPrefix+"fake-export"); err != nil {
		t.Fatal(err)
	}
	if !SignInNeeded(ctx, st) {
		t.Fatal("no sign-in needed before")
	}
	if changed, err := ClearSignIn(ctx, st, "fake-export", 1); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if SignInNeeded(ctx, st) {
		t.Error("sign-in still needed")
	}
	if n := count(t, st, `SELECT COUNT(*) FROM most_gphotos_part WHERE id = ? AND state = ? AND error = 'Stopped'`, p.ID, StateQueued); n != 1 {
		t.Error("the part is not stopped")
	}
	if changed, _ := ClearSignIn(ctx, st, "fake-export", 2); changed {
		t.Error("cleared twice")
	}
}

// TestResumePointsAreEntries: a part can be resumed from every point a zip stream reports, so the
// central directory after the last entry is none of them.
func TestResumePointsAreEntries(t *testing.T) {
	data := zipOf(t, library(), true)
	var at []int64
	_, v := collect()
	v.Boundary = func(offset int64) { at = append(at, offset) }
	if err := ReadStream(bytes.NewReader(data), v); err != nil {
		t.Fatal(err)
	}
	if len(at) != len(library()) || at[0] != 0 {
		t.Fatalf("%d resume points %v, want one for each of the %d entries", len(at), at, len(library()))
	}
	for _, off := range at {
		if Sniff(data[off:]) != FormatZip {
			t.Errorf("no entry starts at %d", off)
		}
	}
}

// describedEntry is a zip entry whose sizes come only after its data, as a writer that cannot go
// back writes it: 4 bytes each, or 8 (zip64), which its header does not announce.
func describedEntry(t *testing.T, name string, method uint16, data []byte, zip64 bool) []byte {
	t.Helper()
	body := data
	if method == zip.Deflate {
		var b bytes.Buffer
		fw, err := flate.NewWriter(&b, flate.BestSpeed)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(data)
		_ = fw.Close()
		body = b.Bytes()
	}
	le := binary.LittleEndian
	out := le.AppendUint32(nil, sigLocal)
	out = le.AppendUint16(out, 45)
	out = le.AppendUint16(out, flagDesc)
	out = le.AppendUint16(out, method)
	out = append(out, make([]byte, 16)...) // time, date, CRC and sizes
	out = le.AppendUint16(out, uint16(len(name)))
	out = le.AppendUint16(out, 0)
	out = append(append(out, name...), body...)
	out = le.AppendUint32(out, sigDescriptor)
	out = le.AppendUint32(out, crc32.ChecksumIEEE(data))
	for _, n := range []int{len(body), len(data)} {
		if zip64 {
			out = le.AppendUint64(out, uint64(n))
		} else {
			out = le.AppendUint32(out, uint32(n))
		}
	}
	return out
}

// TestDescriptorSizes: entries whose sizes follow their data in either width, stored or deflated,
// empty, longer than the read buffer or holding a descriptor's signature themselves.
func TestDescriptorSizes(t *testing.T) {
	dir := "Takeout/Google Photos/Photos from 2019/"
	tricky := append([]byte("PK\x07\x08"), blob(40)...)
	tricky = append(append(tricky, bytes.Repeat([]byte("PKPK\x07PK\x07\x08"), 20_000)...), "PK\x07"...)
	entries := []entry{
		{dir + "empty.jpg", nil},
		{dir + "IMG_0001.jpg", blob(200_000)},
		{dir + "IMG_0001.jpg.json", sidecar("IMG_0001.jpg", t2019, vienna, viennaLon, "Alice Ford")},
		{dir + "IMG_0002.jpg", tricky},
		{dir + "IMG_0002.jpg.json", append([]byte("PK\x07\x08"), sidecar("IMG_0002.jpg", t2019, vienna, viennaLon)...)},
		{dir + "IMG_0003.jpg", blob(1)},
	}
	for _, method := range []uint16{zip.Store, zip.Deflate} {
		for _, zip64 := range []bool{false, true} {
			var data []byte
			for _, e := range entries {
				data = append(data, describedEntry(t, e.name, method, e.data, zip64)...)
			}
			data = append(binary.LittleEndian.AppendUint32(data, sigEnd), make([]byte, 18)...)
			c, v := collect()
			got := map[string][]byte{}
			v.JSON = func(p string, b []byte) error { got[p] = b; return nil }
			if err := ReadStream(bytes.NewReader(data), v); err != nil {
				t.Errorf("method %d, zip64 %v: %v", method, zip64, err)
				continue
			}
			for _, e := range entries {
				if IsJSON(e.name) {
					if !bytes.Equal(got[e.name], e.data) {
						t.Errorf("method %d, zip64 %v: %s has %d bytes, want %d", method, zip64, e.name, len(got[e.name]), len(e.data))
					}
				} else if size, ok := c.media[e.name]; !ok || size != int64(len(e.data)) {
					t.Errorf("method %d, zip64 %v: %s has size %d, want %d", method, zip64, e.name, size, len(e.data))
				}
			}
			if err := ReadStream(bytes.NewReader(data[:len(data)-60]), v); err == nil {
				t.Errorf("method %d, zip64 %v: a stream cut short was read", method, zip64)
			}
		}
	}
}

// TestNetworkChangeInPrecisionMode: a range request open when the phone changes network is asked
// again at once on the new one, however often that happens: it takes none of the retries.
func TestNetworkChangeInPrecisionMode(t *testing.T) {
	withStall(t, time.Hour)
	net := &NetState{}
	net.SetNetwork(false, "wifi-0")
	const moves = 4
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n := hits.Add(1); n <= moves {
			net.SetNetwork(false, fmt.Sprintf("wifi-%d", n))
			<-r.Context().Done() // the old network's connection never answers
			return
		}
		w.Header().Set("Content-Range", "bytes 0-3/100")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("PK\x03\x04"))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rc := &rangeClient{client: srv.Client(), req: Request{URL: srv.URL}, net: net, backoff: []time.Duration{time.Hour}}
	data, total, err := rc.get(ctx, 0, 4)
	if err != nil || total != 100 || string(data) != "PK\x03\x04" || hits.Load() != moves+1 {
		t.Fatalf("%q of %d after %d requests, %v", data, total, hits.Load(), err)
	}
}

// TestPrecisionModeWaitsForWifi: with Wi-Fi only on, a range request cut by a move to a metered
// network is not asked again there.
func TestPrecisionModeWaitsForWifi(t *testing.T) {
	withStall(t, time.Hour)
	net := &NetState{}
	net.SetNetwork(false, "wifi")
	var hits, metered atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if net.Metered() {
			metered.Add(1)
		}
		if hits.Add(1) == 1 {
			net.SetNetwork(true, "cell")
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Range", "bytes 0-3/100")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("PK\x03\x04"))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var asked atomic.Int32
	rc := &rangeClient{client: srv.Client(), req: Request{URL: srv.URL}, net: net, wifiOnly: func() bool {
		// Back on Wi-Fi once the request is seen waiting.
		if asked.Add(1) == 1 {
			go net.SetNetwork(false, "wifi")
		}
		return true
	}}
	data, _, err := rc.get(ctx, 0, 4)
	if err != nil || string(data) != "PK\x03\x04" || hits.Load() != 2 || metered.Load() != 0 || asked.Load() < 2 {
		t.Fatalf("%q after %d requests, %d of them metered, %v", data, hits.Load(), metered.Load(), err)
	}
}
