//go:build goolm

package matrix

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

// TestCatchUpReadsEveryPage catches a chat up over a gap of 230 messages, which the homeserver
// hands out at most 100 at a time: every one arrives, not only the first page. When a later page
// fails, the pages before it are kept.
func TestCatchUpReadsEveryPage(t *testing.T) {
	const gap = 230
	anchor := time.Now().Add(-time.Hour)
	failFrom := -1
	var pages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/context/") {
			fmt.Fprint(w, `{"start":"before","end":"0"}`)
			return
		}
		q := r.URL.Query()
		from, err := strconv.Atoi(q.Get("from"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		if err != nil || q.Get("dir") != "f" || limit <= 0 || limit > 100 {
			t.Errorf("unexpected history request %s", r.URL.RawQuery)
		}
		pages = append(pages, q.Get("from"))
		if from == failFrom {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"errcode":"M_FORBIDDEN","error":"fixture"}`)
			return
		}
		resp := map[string]any{"start": q.Get("from")}
		chunk := []any{}
		for i := from; i < min(from+limit, gap); i++ {
			chunk = append(chunk, map[string]any{"type": "m.room.message", "event_id": fmt.Sprintf("$m%d", i), "sender": alice,
				"origin_server_ts": anchor.Add(time.Duration(i+1) * time.Second).UnixMilli(),
				"content":          map[string]any{"msgtype": "m.text", "body": fmt.Sprint("message ", i)}})
		}
		resp["chunk"] = chunk
		if len(chunk) > 0 {
			resp["end"] = strconv.Itoa(from + len(chunk))
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()
	cli, err := mautrix.NewClient(srv.URL, me, "fixture-token")
	if err != nil {
		t.Fatal(err)
	}
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{ID: "fixture", Metadata: &UserLoginMetadata{UserID: me}}}
	c := &MatrixClient{mc: &MatrixConnector{br: &bridgev2.Bridge{}}, cli: cli, login: login}
	params := bridgev2.FetchMessagesParams{
		Portal:        &bridgev2.Portal{Portal: &database.Portal{PortalKey: networkid.PortalKey{ID: dmRoom}}},
		AnchorMessage: &database.Message{ID: "$anchor", Timestamp: anchor}, Forward: true, Count: 500,
	}
	resp, err := c.FetchMessages(t.Context(), params)
	if err != nil || len(resp.Messages) != gap || resp.Messages[gap-1].ID != "$m229" {
		t.Fatalf("caught up %d of %d messages in pages %v, %v", len(resp.Messages), gap, pages, err)
	}
	params.Count = 120
	if resp, err = c.FetchMessages(t.Context(), params); err != nil || len(resp.Messages) != 120 {
		t.Fatalf("a catch-up limited to 120 messages read %d, %v", len(resp.Messages), err)
	}
	params.Count, failFrom = 500, 100
	if resp, err = c.FetchMessages(t.Context(), params); err != nil || len(resp.Messages) != 100 {
		t.Fatalf("a catch-up whose second page failed kept %d messages, %v", len(resp.Messages), err)
	}
	failFrom = 0
	if _, err = c.FetchMessages(t.Context(), params); err == nil {
		t.Fatal("a catch-up whose first page failed reported no error")
	}
}
