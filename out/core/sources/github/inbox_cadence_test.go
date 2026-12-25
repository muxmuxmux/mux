package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

func TestInboxWeeklyUsesPersistedPollAndIgnoresEarlyWakes(t *testing.T) {
	f := newFixture(t)
	f.poll(t)
	a := f.acc
	a.SetPollCadence(PollWeekly)
	a.SetForeground(true)
	a.Kick()
	if a.wakePoll || !a.NextDue().Equal(f.now.Add(7*24*time.Hour)) {
		t.Fatalf("weekly cadence changed on wake: %v", a.NextDue())
	}
	a = New(Options{Login: f.acc.Login(), Store: f.s, PollCadence: PollWeekly})
	if !a.resume(context.Background()) || !a.NextDue().Equal(time.UnixMilli(f.now.UnixMilli()).Add(7*24*time.Hour)) {
		t.Fatalf("weekly cadence did not resume from stored cursor: %v", a.NextDue())
	}
}

func TestInboxOnDemandAndOffRespectExplicitRequestAndPollFloor(t *testing.T) {
	f := newFixture(t)
	f.poll(t)
	a := f.acc
	a.SetPollCadence(PollOnDemand)
	a.Kick()
	if !a.NextDue().IsZero() || a.wakePoll {
		t.Fatal("on-demand mode scheduled an automatic poll")
	}
	if err := a.SyncNow(); err != nil {
		t.Fatal(err)
	}
	wait, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if a.waitForPoll(wait, false) {
		t.Fatal("explicit request bypassed the provider poll floor")
	}
	a.SetPollCadence(PollOff)
	if a.manualPoll || a.SyncNow() == nil || !a.NextDue().IsZero() {
		t.Fatal("off mode retained or allowed a request")
	}
	a.SetPollCadence(PollOnDemand)
	a.lastPoll = f.now.Add(-2 * time.Minute)
	if err := a.SyncNow(); err != nil {
		t.Fatal(err)
	}
	if err := a.SyncNow(); err != nil {
		t.Fatal(err)
	}
	if !a.waitForPoll(context.Background(), false) || a.manualPoll || !a.pollRunning {
		t.Fatal("explicit requests did not coalesce into one claim")
	}
	if err := a.SyncNow(); err != nil || a.manualPoll {
		t.Fatal("request during a poll should join it")
	}
}

// A poll that fails before it reaches GitHub (its stored cursor cannot be read) waits for the next
// turn like any other failed poll: the runner does not poll again at once.
func TestPollThatCannotReadItsCursorKeepsTheCadence(t *testing.T) {
	f := newFixture(t)
	if err := f.s.SetSourceState(context.Background(), f.acc.ID(), inboxKey, "{not json"); err != nil {
		t.Fatal(err)
	}
	var polls atomic.Int32
	f.acc.synced = func(error) { polls.Add(1) }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.acc.Run(ctx)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for polls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	cancel()
	<-done
	if n := polls.Load(); n != 1 {
		t.Fatalf("polled %d times in a row after a failed poll, want 1", n)
	}
	if d := f.acc.NextDue().Sub(f.now); d != BackgroundEvery {
		t.Fatalf("next poll due in %v after a failed poll, want %v", d, BackgroundEvery)
	}
	if n := f.gh.Count("GET /notifications"); n != 0 {
		t.Fatalf("%d inbox requests without a readable cursor", n)
	}
}

// The inbox's conditional request is its first page's: after a poll that read several pages, the
// next poll sends the first page's Last-Modified, and an unchanged inbox answers 304.
func TestInboxConditionUsesTheFirstPage(t *testing.T) {
	ctx := context.Background()
	const first, second = "Mon, 02 Feb 2026 10:00:00 GMT", "Sun, 01 Feb 2026 09:00:00 GMT"
	var conditions []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/notifications" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "2" {
			w.Header().Set("Last-Modified", second)
			_, _ = w.Write([]byte(`[{"id":"2","subject":{"type":"Commit"},"repository":{"full_name":"example/api"}}]`))
			return
		}
		conditions = append(conditions, r.Header.Get("If-Modified-Since"))
		if r.Header.Get("If-Modified-Since") == first {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Last-Modified", first)
		w.Header().Set("Link", "<"+srv.URL+`/notifications?page=2>; rel="next"`)
		_, _ = w.Write([]byte(`[{"id":"1","subject":{"type":"Commit"},"repository":{"full_name":"example/api"}}]`))
	}))
	defer srv.Close()
	now := time.Now()
	acc := New(Options{Login: "alice", Token: token, Store: openStore(t), Sink: &testSink{}, Log: zerolog.Nop(), API: srv.URL,
		Now: func() time.Time { return now }})
	if err := acc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if err := acc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	if len(conditions) != 2 || conditions[0] != "" || conditions[1] != first {
		t.Fatalf("If-Modified-Since of the polls = %q, want the first page's Last-Modified %q on the second", conditions, first)
	}
}

// github.md "Rate limits": while the inbox request goes unanswered (5xx, or no connection) the
// automatic polls wait one minute, doubling up to an hour; the app coming on screen still polls at
// once, and an answer ends the wait.
func TestUnansweredInboxBacksOff(t *testing.T) {
	ctx := context.Background()
	var status atomic.Int32
	status.Store(http.StatusBadGateway)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	now := time.Now()
	acc := New(Options{Login: "alice", Token: token, Store: openStore(t), Sink: &testSink{}, Log: zerolog.Nop(), API: srv.URL,
		Now: func() time.Time { return now }})
	acc.SetForeground(true)
	for i, want := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		if err := acc.Poll(ctx); err == nil {
			t.Fatal("a 502 is no answer")
		}
		if d := acc.NextDue().Sub(now); d != want*time.Minute {
			t.Fatalf("next poll in %v after %d failures, want %v", d, i+1, want*time.Minute)
		}
		now = now.Add(want * time.Minute)
	}
	// The background interval is never shortened.
	acc.SetForeground(false)
	acc.failWait = 2 * time.Minute
	if d := acc.NextDue().Sub(acc.lastPoll); d != BackgroundEvery {
		t.Fatalf("background poll in %v after a short wait, want %v", d, BackgroundEvery)
	}
	acc.failWait = time.Hour
	// A wake polls as soon as X-Poll-Interval allows, whatever the wait.
	now = acc.lastPoll.Add(time.Minute)
	acc.lastPoll = time.Now().Add(-time.Minute)
	acc.Kick()
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if !acc.waitForPoll(short, false) {
		t.Fatal("a wake waited for the backoff")
	}
	// An answer ends the wait, and so does a refusal that says something about the request.
	status.Store(http.StatusOK)
	if err := acc.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	acc.SetForeground(true)
	if d := acc.NextDue().Sub(now); d != ForegroundEvery {
		t.Fatalf("next poll in %v after an answer, want %v", d, ForegroundEvery)
	}
	srv.Close()
	if err := acc.Poll(ctx); err == nil {
		t.Fatal("polled a closed server")
	}
	if acc.failWait != failWaitFirst {
		t.Fatalf("wait after a network error = %v, want %v", acc.failWait, failWaitFirst)
	}
}
