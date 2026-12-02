package phonetools

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeHost records the events a registry emits and plays the native app's part.
type fakeHost struct {
	mu        sync.Mutex
	events    []map[string]any
	decisions []Decision
	requests  chan map[string]any
}

func newFakeHost() *fakeHost { return &fakeHost{requests: make(chan map[string]any, 16)} }

func (h *fakeHost) emit(e map[string]any) {
	h.mu.Lock()
	h.events = append(h.events, e)
	h.mu.Unlock()
	if e["type"] == "phone.request" {
		h.requests <- e
	}
}

func (h *fakeHost) decide(d Decision) {
	h.mu.Lock()
	h.decisions = append(h.decisions, d)
	h.mu.Unlock()
}

func (h *fakeHost) ofType(t string) []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []map[string]any
	for _, e := range h.events {
		if e["type"] == t {
			out = append(out, e)
		}
	}
	return out
}

func (h *fakeHost) lastDecision() Decision {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.decisions[len(h.decisions)-1]
}

func setup(t *testing.T, opts Options) (*Registry, *fakeHost, Principal) {
	t.Helper()
	h := newFakeHost()
	opts.Emit, opts.OnDecision = h.emit, h.decide
	r := New(opts)
	r.SetCapabilities(Names())
	r.SetHostState(true, true)
	return r, h, r.OpenSession("profile-a")
}

// invokeAsync runs Invoke on its own goroutine.
func invokeAsync(r *Registry, p Principal, name, args, ref string) chan Result {
	ch := make(chan Result, 1)
	go func() { ch <- r.Invoke(context.Background(), p, name, json.RawMessage(args), ref) }()
	return ch
}

func next(t *testing.T, h *fakeHost) map[string]any {
	t.Helper()
	select {
	case e := <-h.requests:
		return e
	case <-time.After(2 * time.Second):
		t.Fatal("no phone.request")
		return nil
	}
}

func wait(t *testing.T, ch chan Result) Result {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(2 * time.Second):
		t.Fatal("Invoke did not return")
		return Result{}
	}
}

func approve(t *testing.T, r *Registry, h *fakeHost, p Principal, name, args string) string {
	t.Helper()
	res := r.Invoke(context.Background(), p, name, json.RawMessage(args), "")
	if res.Outcome != ApprovalRequired || res.ProposalID == "" {
		t.Fatalf("first call = %+v, want approval_required", res)
	}
	if !r.DecideApproval(res.ProposalID, true) {
		t.Fatal("DecideApproval refused")
	}
	d := h.lastDecision()
	if !d.Approved || d.Ref == "" || d.ProposalID != res.ProposalID {
		t.Fatalf("decision = %+v", d)
	}
	return d.Ref
}

func TestBackgroundPrincipalSeesAndRunsNothing(t *testing.T) {
	r, h, p := setup(t, Options{})
	r.SetEnabled(p.Session, "phone.battery.get", true)
	bg := p
	bg.Source = SourceBackground
	if got := r.List(context.Background(), bg); len(got) != 0 {
		t.Fatalf("background List = %d tools", len(got))
	}
	if got := r.List(context.Background(), Principal{Session: p.Session, Profile: p.Profile, Epoch: p.Epoch}); len(got) != 0 {
		t.Fatalf("principal without a source listed %d tools", len(got))
	}
	for _, name := range Names() {
		res := r.Invoke(context.Background(), bg, name, nil, "")
		if res.Outcome != Unavailable {
			t.Fatalf("%s from background = %s", name, res.Outcome)
		}
	}
	if len(h.ofType("phone.request"))+len(h.ofType("phone.approval")) != 0 {
		t.Fatal("background call reached the host")
	}
}

func TestBackgroundCannotUseInteractiveApproval(t *testing.T) {
	r, h, p := setup(t, Options{})
	ref := approve(t, r, h, p, "phone.alarm.open_clock", `{}`)
	bg := p
	bg.Source = SourceBackground
	if res := r.Invoke(context.Background(), bg, "phone.alarm.open_clock", nil, ref); res.Outcome != Unavailable {
		t.Fatalf("background with ref = %s", res.Outcome)
	}
	// The reference is still unused and works for the interactive session.
	ch := invokeAsync(r, p, "phone.alarm.open_clock", `{}`, ref)
	e := next(t, h)
	r.Complete(e["request_id"].(string), OK, json.RawMessage(`{"opened":true}`))
	if res := wait(t, ch); res.Outcome != OK || res.Result["opened"] != true {
		t.Fatalf("interactive = %+v", res)
	}
}

func TestListFiltersCapabilitiesAndShowsEnabled(t *testing.T) {
	r, _, p := setup(t, Options{})
	r.SetCapabilities([]string{"phone.battery.get", "phone.tts.speak", "mux.search", "phone.unknown"})
	r.SetEnabled(p.Session, "phone.battery.get", true)
	got := r.List(context.Background(), p)
	if len(got) != 2 {
		t.Fatalf("List = %+v", got)
	}
	for _, d := range got {
		if !strings.HasPrefix(d.Name, "phone.") || !json.Valid(d.InputSchema) {
			t.Fatalf("bad descriptor %+v", d)
		}
		if d.Name == "phone.battery.get" && (!d.Enabled || d.Consent != ConsentSession || d.ResultClass != ResultCoarse) {
			t.Fatalf("battery = %+v", d)
		}
		if d.Name == "phone.tts.speak" && (d.Consent != ConsentPerUse || d.ResultClass != ResultReceipt) {
			t.Fatalf("tts = %+v", d)
		}
	}
	if res := r.Invoke(context.Background(), p, "phone.flashlight.set", json.RawMessage(`{"enabled":false}`), ""); res.Outcome != Unavailable {
		t.Fatalf("unsupported tool = %s", res.Outcome)
	}
}

func TestNoCapabilitiesUntilHostReports(t *testing.T) {
	r := New(Options{})
	p := r.OpenSession("profile-a")
	if got := r.List(context.Background(), p); len(got) != 0 {
		t.Fatalf("List before capabilities = %d", len(got))
	}
}

func TestSessionToolNeedsOptIn(t *testing.T) {
	r, h, p := setup(t, Options{})
	if res := r.Invoke(context.Background(), p, "phone.battery.get", nil, ""); res.Outcome != NotEnabled {
		t.Fatalf("not enabled = %s", res.Outcome)
	}
	r.SetEnabled(p.Session, "phone.battery.get", true)
	ch := invokeAsync(r, p, "phone.battery.get", ``, "")
	e := next(t, h)
	if e["tool"] != "phone.battery.get" || e["result_class"] != ResultCoarse {
		t.Fatalf("request = %+v", e)
	}
	r.Complete(e["request_id"].(string), OK, json.RawMessage(`{"percent":57,"charging":true,"saver":false,"serial":"X1"}`))
	res := wait(t, ch)
	if res.Outcome != OK || res.Result["percent"] != int64(57) || res.Result["charging"] != true {
		t.Fatalf("battery = %+v", res)
	}
	if _, leaked := res.Result["serial"]; leaked {
		t.Fatal("undeclared field reached the agent")
	}
}

func TestPerUseToolsCannotBeEnabledForSession(t *testing.T) {
	r, _, p := setup(t, Options{})
	if r.SetEnabled(p.Session, "phone.location.current", true) {
		t.Fatal("per-use tool enabled for the session")
	}
	if r.SetEnabled(p.Session, "phone.flashlight.set", true) {
		t.Fatal("flashlight enabled for the session")
	}
}

func TestApprovalBindsExactCall(t *testing.T) {
	r, h, p := setup(t, Options{})
	ref := approve(t, r, h, p, "phone.tts.speak", `{"text":"Hello Alice"}`)
	ap := h.ofType("phone.approval")
	if len(ap) != 1 || ap[0]["tool"] != "phone.tts.speak" || ap[0]["args"].(map[string]any)["text"] != "Hello Alice" {
		t.Fatalf("approval event = %+v", ap)
	}
	if len(h.ofType("phone.approval.closed")) != 1 {
		t.Fatal("card not closed after decision")
	}
	other := r.OpenSession("profile-a")
	cases := []struct {
		name string
		p    Principal
		tool string
		args string
	}{
		{"changed text", p, "phone.tts.speak", `{"text":"Hello Bob"}`},
		{"added locale", p, "phone.tts.speak", `{"text":"Hello Alice","locale":"en-US"}`},
		{"other tool", p, "phone.clipboard.copy_text", `{"text":"Hello Alice"}`},
		{"other session", other, "phone.tts.speak", `{"text":"Hello Alice"}`},
	}
	for _, c := range cases {
		if res := r.Invoke(context.Background(), c.p, c.tool, json.RawMessage(c.args), ref); res.Outcome != Denied {
			t.Fatalf("%s = %s", c.name, res.Outcome)
		}
	}
	if res := r.Invoke(context.Background(), p, "phone.tts.speak", json.RawMessage(`{"text":"Hello Alice"}`), "forged"); res.Outcome != Denied {
		t.Fatalf("forged ref = %s", res.Outcome)
	}
	// Key order does not change the canonical call.
	ch := invokeAsync(r, p, "phone.tts.speak", ` { "text" : "Hello Alice" } `, ref)
	e := next(t, h)
	r.Complete(e["request_id"].(string), OK, json.RawMessage(`{"status":"spoken","text":"Hello Alice"}`))
	res := wait(t, ch)
	if res.Outcome != OK || res.Result["status"] != "spoken" || len(res.Result) != 1 {
		t.Fatalf("tts = %+v", res)
	}
	// Single use.
	if res := r.Invoke(context.Background(), p, "phone.tts.speak", json.RawMessage(`{"text":"Hello Alice"}`), ref); res.Outcome != Denied {
		t.Fatalf("replay = %s", res.Outcome)
	}
}

func TestDeniedApprovalGivesNoRef(t *testing.T) {
	r, h, p := setup(t, Options{})
	res := r.Invoke(context.Background(), p, "phone.camera.capture_photo", nil, "")
	if !r.DecideApproval(res.ProposalID, false) {
		t.Fatal("decline refused")
	}
	if d := h.lastDecision(); d.Approved || d.Ref != "" {
		t.Fatalf("decline = %+v", d)
	}
	if r.DecideApproval(res.ProposalID, true) {
		t.Fatal("second decision accepted")
	}
}

func TestApprovalNeedsForegroundAndExpires(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	r, h, p := setup(t, Options{Now: clock, ApprovalTTL: time.Minute})
	res := r.Invoke(context.Background(), p, "phone.alarm.open_clock", nil, "")
	r.SetHostState(true, false) // locked: the card closes
	if r.DecideApproval(res.ProposalID, true) {
		t.Fatal("approval accepted after lock")
	}
	r.SetHostState(true, true)
	ref := approve(t, r, h, p, "phone.alarm.open_clock", `{}`)
	mu.Lock()
	now = now.Add(2 * time.Minute)
	mu.Unlock()
	if res := r.Invoke(context.Background(), p, "phone.alarm.open_clock", nil, ref); res.Outcome != Denied {
		t.Fatalf("expired ref = %s", res.Outcome)
	}
}

func TestOneApprovalCardAtATime(t *testing.T) {
	r, _, p := setup(t, Options{})
	first := r.Invoke(context.Background(), p, "phone.alarm.open_clock", nil, "")
	if res := r.Invoke(context.Background(), p, "phone.tts.speak", json.RawMessage(`{"text":"hi"}`), ""); res.Outcome != Busy {
		t.Fatalf("second card = %s", res.Outcome)
	}
	r.DecideApproval(first.ProposalID, false)
	if res := r.Invoke(context.Background(), p, "phone.tts.speak", json.RawMessage(`{"text":"hi"}`), ""); res.Outcome != ApprovalRequired {
		t.Fatalf("after decision = %s", res.Outcome)
	}
}

func TestRevocationInvalidatesApprovalsAndRequests(t *testing.T) {
	r, h, p := setup(t, Options{})
	r.SetEnabled(p.Session, "phone.battery.get", true)
	r.SetEnabled(p.Session, "phone.network.get", true)
	ref := approve(t, r, h, p, "phone.alarm.open_clock", `{}`)
	ch := invokeAsync(r, p, "phone.network.get", ``, "")
	e := next(t, h)
	r.SetEnabled(p.Session, "phone.battery.get", false) // raises the epoch
	if res := wait(t, ch); res.Outcome != Cancelled {
		t.Fatalf("in-flight after revoke = %s", res.Outcome)
	}
	if c := h.ofType("phone.cancel"); len(c) != 1 || c[0]["request_id"] != e["request_id"] {
		t.Fatalf("cancel events = %+v", c)
	}
	if r.Complete(e["request_id"].(string), OK, json.RawMessage(`{"connected":true}`)) {
		t.Fatal("late completion accepted")
	}
	if res := r.Invoke(context.Background(), p, "phone.network.get", nil, ""); res.Outcome != Cancelled {
		t.Fatalf("stale principal = %s", res.Outcome)
	}
	cur, _ := r.Current(p.Session)
	if res := r.Invoke(context.Background(), cur, "phone.alarm.open_clock", nil, ref); res.Outcome != Denied {
		t.Fatalf("pre-revoke ref = %s", res.Outcome)
	}
}

func TestEndSession(t *testing.T) {
	r, h, p := setup(t, Options{})
	r.Invoke(context.Background(), p, "phone.alarm.open_clock", nil, "")
	r.EndSession(p.Session)
	if len(h.ofType("phone.approval.closed")) != 1 {
		t.Fatal("card stayed open")
	}
	if got := r.List(context.Background(), p); len(got) != 0 {
		t.Fatal("ended session still lists tools")
	}
	if res := r.Invoke(context.Background(), p, "phone.alarm.open_clock", nil, ""); res.Outcome != Unavailable {
		t.Fatalf("ended session = %s", res.Outcome)
	}
}

func TestBackgroundCancelsForegroundWork(t *testing.T) {
	r, h, p := setup(t, Options{})
	ref := approve(t, r, h, p, "phone.flashlight.set", `{"enabled":true}`)
	ch := invokeAsync(r, p, "phone.flashlight.set", `{"enabled":true}`, ref)
	e := next(t, h)
	r.SetHostState(false, true)
	if res := wait(t, ch); res.Outcome != Cancelled {
		t.Fatalf("after background = %s", res.Outcome)
	}
	c := h.ofType("phone.cancel")
	if len(c) != 1 || c[0]["request_id"] != e["request_id"] || c[0]["reason"] != "background" {
		t.Fatalf("cancel = %+v", c)
	}
	if res := r.Invoke(context.Background(), p, "phone.flashlight.set", json.RawMessage(`{"enabled":false}`), ""); res.Outcome != ForegroundRequired {
		t.Fatalf("while background = %s", res.Outcome)
	}
}

func TestBatteryContinuesInBackground(t *testing.T) {
	r, h, p := setup(t, Options{})
	r.SetEnabled(p.Session, "phone.battery.get", true)
	ch := invokeAsync(r, p, "phone.battery.get", ``, "")
	e := next(t, h)
	r.SetHostState(false, false)
	r.Complete(e["request_id"].(string), OK, json.RawMessage(`{"percent":10}`))
	if res := wait(t, ch); res.Outcome != OK {
		t.Fatalf("battery = %s", res.Outcome)
	}
}

func TestFlashlightOffNeedsNoApproval(t *testing.T) {
	r, h, p := setup(t, Options{})
	ch := invokeAsync(r, p, "phone.flashlight.set", `{"enabled":false}`, "")
	e := next(t, h)
	r.Complete(e["request_id"].(string), OK, json.RawMessage(`{"enabled":false}`))
	if res := wait(t, ch); res.Outcome != OK || res.Result["enabled"] != false {
		t.Fatalf("off = %+v", res)
	}
	if res := r.Invoke(context.Background(), p, "phone.flashlight.set", json.RawMessage(`{"enabled":true}`), ""); res.Outcome != ApprovalRequired {
		t.Fatalf("on = %s", res.Outcome)
	}
}

func TestQueueBusyAndOrder(t *testing.T) {
	r, h, p := setup(t, Options{})
	r.SetEnabled(p.Session, "phone.battery.get", true)
	var chans []chan Result
	chans = append(chans, invokeAsync(r, p, "phone.battery.get", ``, ""))
	first := next(t, h)
	for i := 0; i < MaxQueued; i++ {
		chans = append(chans, invokeAsync(r, p, "phone.battery.get", ``, ""))
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		r.mu.Lock()
		n := len(r.queue)
		r.mu.Unlock()
		if n == MaxQueued || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if res := r.Invoke(context.Background(), p, "phone.battery.get", nil, ""); res.Outcome != Busy {
		t.Fatalf("over queue = %s", res.Outcome)
	}
	r.Complete(first["request_id"].(string), OK, json.RawMessage(`{"percent":1}`))
	for i := 0; i < MaxQueued; i++ {
		e := next(t, h)
		r.Complete(e["request_id"].(string), OK, json.RawMessage(`{"percent":2}`))
	}
	for _, ch := range chans {
		if res := wait(t, ch); res.Outcome != OK {
			t.Fatalf("queued = %s", res.Outcome)
		}
	}
}

func TestTimeoutAndLateCompletion(t *testing.T) {
	r, h, p := setup(t, Options{Deadline: 30 * time.Millisecond})
	r.SetEnabled(p.Session, "phone.device.get", true)
	ch := invokeAsync(r, p, "phone.device.get", ``, "")
	e := next(t, h)
	if res := wait(t, ch); res.Outcome != Timeout {
		t.Fatalf("timeout = %s", res.Outcome)
	}
	if c := h.ofType("phone.cancel"); len(c) != 1 || c[0]["reason"] != "timeout" {
		t.Fatalf("cancel = %+v", c)
	}
	if r.Complete(e["request_id"].(string), OK, json.RawMessage(`{"platform":"android"}`)) {
		t.Fatal("late completion accepted")
	}
}

func TestDuplicateCompletionIsHarmless(t *testing.T) {
	r, h, p := setup(t, Options{})
	r.SetEnabled(p.Session, "phone.device.get", true)
	ch := invokeAsync(r, p, "phone.device.get", ``, "")
	e := next(t, h)
	id := e["request_id"].(string)
	if !r.Complete(id, OK, json.RawMessage(`{"platform":"android","os_major":16,"form_factor":"phone","app_version":"0.2612.1"}`)) {
		t.Fatal("completion refused")
	}
	if r.Complete(id, Denied, nil) || r.Complete("unknown", OK, nil) {
		t.Fatal("duplicate or unknown completion accepted")
	}
	res := wait(t, ch)
	if res.Outcome != OK || res.Result["os_major"] != int64(16) || res.Result["app_version"] != "0.2612.1" {
		t.Fatalf("device = %+v", res)
	}
}

func TestContextCancel(t *testing.T) {
	r, h, p := setup(t, Options{})
	r.SetEnabled(p.Session, "phone.device.get", true)
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan Result, 1)
	go func() { ch <- r.Invoke(ctx, p, "phone.device.get", nil, "") }()
	next(t, h)
	cancel()
	if res := wait(t, ch); res.Outcome != Cancelled {
		t.Fatalf("ctx cancel = %s", res.Outcome)
	}
	if len(h.ofType("phone.cancel")) != 1 {
		t.Fatal("host not told to cancel")
	}
}

func TestHostCannotSmuggleValues(t *testing.T) {
	r, h, p := setup(t, Options{})
	ref := approve(t, r, h, p, "phone.location.current", `{}`)
	ch := invokeAsync(r, p, "phone.location.current", `{}`, ref)
	e := next(t, h)
	if e["args"].(map[string]any)["precision"] != "approximate" {
		t.Fatalf("args = %+v", e["args"])
	}
	r.Complete(e["request_id"].(string), OK, json.RawMessage(
		`{"precision":"precise","accuracy_m":12.5,"fix_age_ms":400,"lat":45.4,"lon":-75.7}`))
	res := wait(t, ch)
	if res.Outcome != OK {
		t.Fatalf("location = %s", res.Outcome)
	}
	if res.Result["precision"] != "approximate" || res.Result["accuracy_m"] != float64(ApproximateMinAccuracyM) {
		t.Fatalf("approximate result not kept coarse: %+v", res.Result)
	}
	if _, ok := res.Result["lat"]; ok {
		t.Fatal("coordinates reached the agent")
	}

	ref = approve(t, r, h, p, "phone.contacts.pick", `{"field":"phone"}`)
	ch = invokeAsync(r, p, "phone.contacts.pick", `{"field":"phone"}`, ref)
	e = next(t, h)
	r.Complete(e["request_id"].(string), OK, json.RawMessage(`{"picked":true,"field":"+1 613 555 0101"}`))
	res = wait(t, ch)
	if res.Result["picked"] != true || res.Result["field"] != nil {
		t.Fatalf("contact receipt = %+v", res.Result)
	}
}

func TestUnknownHostOutcomeBecomesUnavailable(t *testing.T) {
	r, h, p := setup(t, Options{})
	r.SetEnabled(p.Session, "phone.device.get", true)
	ch := invokeAsync(r, p, "phone.device.get", ``, "")
	e := next(t, h)
	r.Complete(e["request_id"].(string), ApprovalRequired, nil)
	if res := wait(t, ch); res.Outcome != Unavailable {
		t.Fatalf("outcome = %s", res.Outcome)
	}
}

func TestArgumentBounds(t *testing.T) {
	r, _, p := setup(t, Options{})
	r.SetEnabled(p.Session, "phone.sensors.sample", true)
	bad := []struct{ tool, args string }{
		{"phone.sensors.sample", `{}`},
		{"phone.sensors.sample", `{"kind":"heart_rate"}`},
		{"phone.sensors.sample", `{"kind":"light","durationMs":2001}`},
		{"phone.sensors.sample", `{"kind":"light","rateHz":21}`},
		{"phone.sensors.sample", `{"kind":"light","rateHz":1.5}`},
		{"phone.location.current", `{"timeoutMs":15001}`},
		{"phone.location.current", `{"precision":"exact"}`},
		{"phone.clipboard.paste_text", `{"maxChars":1025}`},
		{"phone.clipboard.copy_text", `{}`},
		{"phone.clipboard.copy_text", `{"text":""}`},
		{"phone.clipboard.copy_text", `{"text":"` + strings.Repeat("a", 1025) + `"}`},
		{"phone.clipboard.copy_text", `{"text":"a\u0000b"}`},
		{"phone.photo.pick", `{"maxItems":4}`},
		{"phone.photo.pick", `{"kind":"video"}`},
		{"phone.contacts.pick", `{"field":"address"}`},
		{"phone.tts.speak", `{"text":"` + strings.Repeat("a", 501) + `"}`},
		{"phone.tts.speak", `{"text":"hi","locale":"../../x"}`},
		{"phone.flashlight.set", `{}`},
		{"phone.flashlight.set", `{"enabled":"yes"}`},
		{"phone.battery.get", `{"extra":1}`},
		{"phone.battery.get", `[]`},
		{"phone.battery.get", `{} {}`},
	}
	for _, b := range bad {
		if res := r.Invoke(context.Background(), p, b.tool, json.RawMessage(b.args), ""); res.Outcome != InvalidArgument {
			t.Fatalf("%s %s = %s", b.tool, b.args, res.Outcome)
		}
	}
	// 1,024 characters of multi-byte text is within bounds.
	res := r.Invoke(context.Background(), p, "phone.clipboard.copy_text", json.RawMessage(`{"text":"`+strings.Repeat("é", 1024)+`"}`), "")
	if res.Outcome != ApprovalRequired {
		t.Fatalf("1024 runes = %s", res.Outcome)
	}
}

func TestSensorSummary(t *testing.T) {
	r, h, p := setup(t, Options{})
	r.SetEnabled(p.Session, "phone.sensors.sample", true)
	ch := invokeAsync(r, p, "phone.sensors.sample", `{"kind":"accelerometer"}`, "")
	e := next(t, h)
	args := e["args"].(map[string]any)
	if args["durationMs"] != int64(500) || args["rateHz"] != int64(10) {
		t.Fatalf("defaults = %+v", args)
	}
	if e["deadline_ms"] != int64(3500) {
		t.Fatalf("deadline = %v", e["deadline_ms"])
	}
	r.Complete(e["request_id"].(string), OK, json.RawMessage(
		`{"kind":"accelerometer","samples":5,"min":[0.1,0.2,9.7],"max":[0.3,0.4,9.9],"mean":[0.2,0.3,9.8],"series":[[1,2,3]]}`))
	res := wait(t, ch)
	if res.Result["samples"] != int64(5) || len(res.Result["mean"].([]float64)) != 3 || res.Result["series"] != nil {
		t.Fatalf("sensors = %+v", res.Result)
	}
}

func TestAuditHoldsNoPayloads(t *testing.T) {
	r, h, p := setup(t, Options{})
	secret := "Alice's door code 4242"
	ref := approve(t, r, h, p, "phone.clipboard.copy_text", `{"text":"`+secret+`"}`)
	ch := invokeAsync(r, p, "phone.clipboard.copy_text", `{"text":"`+secret+`"}`, ref)
	e := next(t, h)
	r.Complete(e["request_id"].(string), OK, json.RawMessage(`{"copied":true}`))
	wait(t, ch)
	r.Invoke(context.Background(), p, "not.a.tool", json.RawMessage(`{"x":"`+secret+`"}`), "")
	audit := r.Audit()
	data, _ := json.Marshal(audit)
	if strings.Contains(string(data), "4242") || strings.Contains(string(data), "not.a.tool") {
		t.Fatalf("audit leaked a payload: %s", data)
	}
	var outcomes []Outcome
	for _, a := range audit {
		outcomes = append(outcomes, a.Outcome)
	}
	if len(audit) != 3 || outcomes[0] != ApprovalRequired || outcomes[1] != OK || outcomes[2] != Unavailable {
		t.Fatalf("audit = %+v", audit)
	}
}

func TestOnlyPhoneNamespace(t *testing.T) {
	for _, n := range Names() {
		if !strings.HasPrefix(n, "phone.") {
			t.Fatalf("tool %q is outside phone.*", n)
		}
		tool, _ := Lookup(n)
		if !json.Valid([]byte(tool.Schema)) {
			t.Fatalf("%s schema is not JSON", n)
		}
	}
}
