package api

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestCallLogAPI sends a fake call log through the API: the calls become call items of the
// androidcalllog:device account, a missed call notifies only once the user turned that on.
func TestCallLogAPI(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	core, err := New(Config{DataDir: t.TempDir(), LogLevel: "warn", Networks: []string{"whatsapp"}})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Shutdown()
	var mu sync.Mutex
	var added []map[string]any
	core.SetEventHandler(func(data []byte) {
		var m map[string]any
		if json.Unmarshal(data, &m) == nil && m["type"] == "item.added" {
			mu.Lock()
			added = append(added, m)
			mu.Unlock()
		}
	})
	call := func(req string) map[string]any {
		t.Helper()
		var resp Response
		_ = json.Unmarshal(core.Call([]byte(req)), &resp)
		if !resp.OK {
			t.Fatalf("%s: %s", req, resp.Error)
		}
		m, _ := resp.Result.(map[string]any)
		return m
	}
	now := time.Now().UnixMilli()
	row := func(id, typ int, ago time.Duration) string {
		return `{"id":` + itoa(id) + `,"number":"613 555 0100","type":` + itoa(typ) + `,"date":` + itoa64(now-ago.Milliseconds()) + `,"duration":0}`
	}
	if st := call(`{"method":"calllog.state"}`); st["last_id"] != float64(0) || st["full_due"] != true || st["notify_missed"] != false {
		t.Fatalf("state before: %v", st)
	}
	res := call(`{"method":"calllog.sync","params":{"region":"CA","full":true,"calls":[` + row(1, 3, time.Minute) + `]}}`)
	if res["added"] != float64(1) || res["last_id"] != float64(1) {
		t.Fatalf("sync: %v", res)
	}
	call(`{"method":"calllog.set_notify","params":{"on":true}}`)
	call(`{"method":"calllog.sync","params":{"region":"CA","calls":[` + row(2, 3, time.Minute) + `]}}`)
	if st := call(`{"method":"calllog.state"}`); st["last_id"] != float64(2) || st["full_due"] != false || st["notify_missed"] != true {
		t.Fatalf("state after: %v", st)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(added) != 2 {
		t.Fatalf("item.added events: %d", len(added))
	}
	for i, evt := range added {
		item := evt["item"].(map[string]any)
		info, _ := evt["call"].(map[string]any)
		if item["kind"] != "call" || item["account_id"] != "androidcalllog:device" || !strings.HasPrefix(item["summary"].(string), "Missed call") || info["state"] != "missed" {
			t.Errorf("event %d: %v / %v", i, item, info)
		}
	}
	if added[0]["notify"] == true || added[1]["notify"] != true {
		t.Errorf("notify: %v, %v", added[0]["notify"], added[1]["notify"])
	}
}

func itoa(n int) string { return itoa64(int64(n)) }

// TestCallTranscriptBeforeAndAfterSync saves a live call transcript by its call-log row before the
// row is synced, and finds it on the call item once it is (phone.md "Live transcription").
func TestCallTranscriptBeforeAndAfterSync(t *testing.T) {
	t.Setenv("TMPDIR", os.Getenv("TMPDIR"))
	t.Setenv("HOME", os.Getenv("HOME"))
	core, err := New(Config{DataDir: t.TempDir(), LogLevel: "warn", Networks: []string{"whatsapp"}})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Shutdown()
	call := func(req string) (map[string]any, Response) {
		t.Helper()
		var resp Response
		_ = json.Unmarshal(core.Call([]byte(req)), &resp)
		m, _ := resp.Result.(map[string]any)
		return m, resp
	}
	if _, resp := call(`{"method":"calllog.put_transcript","params":{"call_id":7,"text":"  "}}`); resp.OK {
		t.Fatal("an empty transcript was accepted")
	}
	res, resp := call(`{"method":"calllog.put_transcript","params":{"call_id":7,"lang":"en","text":"Hello Bob"}}`)
	if !resp.OK || res["item_id"] != float64(0) {
		t.Fatalf("before sync: %v %s", res, resp.Error)
	}
	now := time.Now().UnixMilli()
	if _, resp := call(`{"method":"calllog.sync","params":{"region":"CA","full":true,"calls":[{"id":7,"number":"613 555 0101","type":2,"date":` + itoa64(now) + `,"duration":30}]}}`); !resp.OK {
		t.Fatal(resp.Error)
	}
	item, err := core.Store.ItemByNativeID(core.ctx, "androidcalllog/call/7")
	if err != nil || item == nil {
		t.Fatalf("call item: %v %v", item, err)
	}
	texts, err := core.Store.ItemTexts(core.ctx, []int64{item.ID})
	if err != nil || len(texts) != 1 || texts[0].Text != "Hello Bob" || texts[0].Kind != "transcript" || texts[0].Engine != "whisper.cpp live microphone" {
		t.Fatalf("texts: %+v %v", texts, err)
	}
	res, resp = call(`{"method":"calllog.put_transcript","params":{"call_id":7,"lang":"en","text":"Hello Bob, again"}}`)
	if !resp.OK || res["item_id"] != float64(item.ID) {
		t.Fatalf("after sync: %v %s", res, resp.Error)
	}
}
