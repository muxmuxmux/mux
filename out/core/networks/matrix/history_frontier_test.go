package matrix

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"

	"most/core/localmx"
)

func TestMatrixScopedHistoryUsesLatestThenCursorWithoutAnchor(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_matrix/client/v3/rooms/!fixture:example.test/messages" ||
			r.URL.Query().Get("dir") != "b" || r.URL.Query().Get("limit") != "25" ||
			r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("unexpected exact history request")
			http.Error(w, "fixture mismatch", http.StatusBadRequest)
			return
		}
		switch requests.Add(1) {
		case 1:
			if r.URL.Query().Get("from") != "" {
				t.Error("initial call invented an anchor")
			}
			fmt.Fprint(w, `{"chunk":[],"end":"older-fixture"}`)
		case 2:
			if r.URL.Query().Get("from") != "older-fixture" {
				t.Error("next call lost the provider cursor")
			}
			fmt.Fprint(w, `{"chunk":[]}`)
		default:
			t.Error("unexpected extra page")
		}
	}))
	defer srv.Close()
	const self id.UserID = "@self:example.test"
	cli, err := mautrix.NewClient(srv.URL, self, "fixture-token")
	if err != nil {
		t.Fatal(err)
	}
	login := &bridgev2.UserLogin{UserLogin: &database.UserLogin{
		ID: "fixture", Metadata: &UserLoginMetadata{UserID: self},
	}}
	c := &MatrixClient{cli: cli, login: login}
	params := bridgev2.FetchMessagesParams{Portal: &bridgev2.Portal{Portal: &database.Portal{
		PortalKey: networkid.PortalKey{ID: "!fixture:example.test"},
	}}, Count: 25}
	ctx := t.Context()
	revoked := localmx.WithOlderHistoryGuard(ctx, func() bool { return false })
	if _, err := c.FetchMessages(revoked, params); !errors.Is(err, context.Canceled) || requests.Load() != 0 {
		t.Fatalf("revoked call got to the provider: %v", err)
	}
	first, err := c.FetchMessages(ctx, params)
	if err != nil || first == nil || !first.HasMore || len(first.Messages) != 0 {
		t.Fatalf("empty checked page with cursor = %+v, %v", first, err)
	}
	params.Cursor = first.Cursor
	last, err := c.FetchMessages(ctx, params)
	if err != nil || last == nil || last.HasMore || requests.Load() != 2 {
		t.Fatalf("exhausted page = %+v, %v", last, err)
	}
}
