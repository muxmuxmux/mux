package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"most/core/muxai"
	"most/core/store"
	"most/core/toolbroker"
)

type matterCompactionProvider struct {
	t       *testing.T
	summary string
	calls   int
}

func (*matterCompactionProvider) Name() string { return "fixture" }

func (p *matterCompactionProvider) Stream(_ context.Context, req muxai.Request, emit func(muxai.Event)) error {
	p.t.Helper()
	p.calls++
	var evidence string
	for _, item := range req.Items {
		evidence += item.Text + string(item.Result)
	}
	if req.Compaction {
		if !strings.Contains(evidence, "Covered fictional reply") || strings.Contains(evidence, "Current fictional question") {
			p.t.Fatalf("wrong Matter compaction span: %s", evidence)
		}
		emit(muxai.Event{Type: muxai.EventTextDelta, Text: p.summary})
	} else {
		if !strings.Contains(evidence, p.summary) || !strings.Contains(evidence, "Current fictional question") || strings.Contains(evidence, "Covered fictional reply") {
			p.t.Fatalf("wrong compacted Matter payload: %s", evidence)
		}
		emit(muxai.Event{Type: muxai.EventTextDelta, Text: "A new reply"})
	}
	emit(muxai.Event{Type: muxai.EventDone, Model: "fixture-model"})
	return nil
}

func TestMatterCompactionStoresExactSummaryAndRevalidatesItsSources(t *testing.T) {
	c, _ := newBareCore(t)
	profile := store.GlobalProfile
	local := time.FixedZone("local", -5*60*60)
	now := c.now().In(local)
	then := now.AddDate(0, 0, -2).UnixMilli()
	row, err := c.Store.SaveInboxFollowup(c.ctx, profile, store.InboxFollowup{
		InboxFollowupState: store.InboxFollowupState{Title: "Fixture Matter", Status: "open"},
	}, then, "Created")
	if err != nil {
		t.Fatal(err)
	}
	const accountID, sourceID = "telegram:matter-fixture", "fixture-message"
	if err := c.Store.UpsertAccount(c.ctx, &store.Account{ID: accountID, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	chat, _, err := c.Store.EnsureConversation(c.ctx, "fixture-chat", accountID, "dm")
	if err != nil {
		t.Fatal(err)
	}
	source := &store.Item{AccountID: accountID, ConversationID: chat, Kind: "message", NativeID: sourceID,
		TS: then, Payload: json.RawMessage(`{"body":"Fixture message"}`), Summary: "Fixture message"}
	if _, err := c.Store.InsertItem(c.ctx, source, false); err != nil {
		t.Fatal(err)
	}
	members, err := c.reads.LoadMembership(c.ctx)
	if err != nil {
		t.Fatal(err)
	}
	link, _, err := c.resolveFollowupLink(c.ctx, members, profile, store.InboxFollowupLink{Kind: "message", ID: source.ID, ConversationID: chat})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		for j, entry := range []store.InboxFollowupEntry{
			{Kind: "user", Text: "Earlier fictional question"},
			{Kind: "assistant", Text: "Covered fictional reply", Links: []store.InboxFollowupLink{link}},
		} {
			entry.Operation, entry.TS, entry.Revision = fmt.Sprintf("old:%d:%d", i, j), then+int64(i*2+j+1), row.Revision
			if _, err := c.Store.AppendInboxFollowupTimeline(c.ctx, profile, row.ID, entry); err != nil {
				t.Fatal(err)
			}
		}
	}
	s := &followupTurnSession{core: c, profile: profile, id: row.ID, turnID: "turn_fixture"}
	if err := s.Append(c.ctx, muxai.Item{ID: "current", Kind: muxai.KindUser, Trust: muxai.TrustUserInstruction, Text: "Current fictional question"}); err != nil {
		t.Fatal(err)
	}
	const summary = "Saved fictional summary\n\n- Exact text  \n"
	provider := &matterCompactionProvider{t: t, summary: summary}
	turn := &muxai.Turn{Provider: provider, Model: "fixture-model", Session: s, MaxCalls: 2,
		Now: func() time.Time { return now }, Zone: func() *time.Location { return local }}
	if result := turn.Run(c.ctx); result.Status != muxai.StatusCompleted || provider.calls != 2 {
		t.Fatalf("Matter run: %+v, %d calls", result, provider.calls)
	}
	detail, err := c.followupView(c.ctx, members, profile, row, true)
	if err != nil {
		t.Fatal(err)
	}
	var marker *inboxFollowupEntryView
	for _, entry := range detail.Timeline {
		if entry.Kind == "compaction" {
			marker = &entry
		}
	}
	if len(detail.Timeline) != 20 || marker == nil || marker.Text != summary || len(marker.Links) != 1 {
		t.Fatalf("timeline has %d entries, marker %+v", len(detail.Timeline), marker)
	}
	otherTurn := &followupTurnSession{core: c, profile: profile, id: row.ID, turnID: "turn_later"}
	checkSummary := func(want bool) {
		t.Helper()
		items, err := otherTurn.Items(c.ctx)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, item := range items {
			found = found || item.Kind == muxai.KindCompaction && item.Text == summary && item.Trust == muxai.TrustModelSummary
			if strings.Contains(item.Text, "Covered fictional reply") {
				t.Fatal("a covered or revoked source entered a later Matter request")
			}
		}
		if found != want {
			t.Fatalf("summary present = %v, want %v", found, want)
		}
	}
	checkSummary(true)
	if err := c.Store.DeleteItemForMe(c.ctx, sourceID); err != nil {
		t.Fatal(err)
	}
	checkSummary(false)
	detail, err = c.followupView(c.ctx, members, profile, row, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range detail.Timeline {
		if entry.Kind == "compaction" && entry.Text != "" {
			t.Fatal("visible summary survived its revoked source")
		}
	}
}

func TestMuxAIMatterDetailsSkipCurrentAndUnavailableHistory(t *testing.T) {
	c, _ := newBareCore(t)
	profile := store.GlobalProfile
	row, err := c.Store.SaveInboxFollowup(c.ctx, profile, store.InboxFollowup{
		InboxFollowupState: store.InboxFollowupState{Title: "Book an eye test", Status: "open"},
	}, 10, "Created")
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Store.SaveInboxFollowupTrigger(c.ctx, profile, row.ID, row.Revision, 11,
		store.InboxFollowupTrigger{Kind: "alarm", Enabled: true, AlarmAt: 100}, false)
	if err != nil {
		t.Fatal(err)
	}
	row, err = c.Store.InboxFollowup(c.ctx, profile, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, entry := range []store.InboxFollowupEntry{
		{Operation: "prior:user", Kind: "user", Text: "I prefer Thursday."},
		{Operation: "prior:assistant", Kind: "assistant", Text: "Thursday is available."},
		{Operation: "prior:deleted-source", Kind: "assistant", Text: "DeletedSourceMarker",
			Links: []store.InboxFollowupLink{{Kind: "message", ID: 9000, ConversationID: 9001, Anchor: "old"}}},
		{Operation: "turn_current:user", Kind: "user", Text: "CurrentTurnMarker"},
	} {
		entry.TS, entry.Revision = int64(12+i), row.Revision
		if _, err := c.Store.AppendInboxFollowupTimeline(c.ctx, profile, row.ID, entry); err != nil {
			t.Fatal(err)
		}
	}
	scope := toolbroker.Grant{Profiles: []string{profile}, AllAccounts: true}
	call := &toolbroker.Call{Profile: profile, Source: toolbroker.SourceMuxAI, Grant: scope, SessionID: "turn_current",
		Args: json.RawMessage(fmt.Sprintf(`{"profile_id":%q,"ids":[%d]}`, profile, row.ID))}
	result, err := c.muxGetMatters(c.ctx, call)
	if err != nil {
		t.Fatal(err)
	}
	body := string(result.Data)
	user, assistant := strings.Index(body, "I prefer Thursday."), strings.Index(body, "Thursday is available.")
	if user < 0 || assistant <= user || strings.Contains(body, "DeletedSourceMarker") || strings.Contains(body, "CurrentTurnMarker") ||
		!strings.Contains(body, `"execution":"retired"`) || !strings.Contains(body, `"alarm_at":100`) {
		t.Fatalf("unexpected Matter detail: %s", body)
	}
	overview, ids, err := c.matterOverviewItem(c.ctx, call)
	if err != nil || overview.Trust != muxai.TrustQuotedData || len(ids) != 1 || ids[0] != row.ID ||
		!strings.Contains(overview.Text, "Book an eye test") || strings.Contains(overview.Text, "Thursday") {
		t.Fatalf("unexpected Matter overview: %+v, %v, %v", overview, ids, err)
	}
}

func TestMuxAIIncomingMatterOverviewRequiresLiveScope(t *testing.T) {
	c, _ := newBareCore(t)
	profile := store.GlobalProfile
	_, err := c.Store.SaveInboxFollowup(c.ctx, profile, store.InboxFollowup{
		InboxFollowupState: store.InboxFollowupState{Title: "Renew the library card", Status: "open",
			Summary: strings.Repeat("a", 512)},
	}, 10, "Created")
	if err != nil {
		t.Fatal(err)
	}
	call := &toolbroker.Call{Profile: profile, Source: toolbroker.SourceMuxAIBackground, SessionID: "incoming_fixture",
		Grant: toolbroker.Grant{Profiles: []string{profile}, AllAccounts: true, Scopes: []toolbroker.Scope{toolbroker.ScopeMatterBackground}}}
	refs := []store.AnalyzerRef{{ItemID: 10, ConversationID: 20}}
	live := true
	ctx := withMatterBackground(c.ctx, profile, refs, func(context.Context) error {
		if !live {
			return errors.New("access changed")
		}
		return nil
	})
	item, _, err := c.matterOverviewItem(ctx, call)
	if err != nil || item.Trust != muxai.TrustQuotedData || !strings.Contains(item.Text, "Renew the library card") ||
		strings.Contains(item.Text, strings.Repeat("a", 193)) {
		t.Fatalf("unexpected incoming overview: %+v %v", item, err)
	}
	live = false
	if item, _, err := c.matterOverviewItem(ctx, call); err == nil || item.Text != "" {
		t.Fatalf("revoked incoming scope returned context: %+v %v", item, err)
	}
}
