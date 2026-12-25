package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"most/core/store"
)

type analyzerFake func(context.Context, []analyzerCandidate) ([]analyzerProposal, error)

func (f analyzerFake) Propose(ctx context.Context, input []analyzerCandidate) ([]analyzerProposal, error) {
	return f(ctx, input)
}

func setAnalyzerEnabledForTest(t *testing.T, ctx context.Context, st *store.Store, profile string, enabled bool) {
	t.Helper()
	scope, err := st.AnalyzerScope(ctx, profile)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetAnalyzerEnabled(ctx, profile, scope.Generation, enabled); err != nil {
		t.Fatal(err)
	}
}

func TestAnalyzerBatchBoundsReplayAndRevocation(t *testing.T) {
	var ms atomic.Int64
	base := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	ms.Store(base.UnixMilli())
	c, _ := newBareCoreWith(t, func() time.Time { return time.UnixMilli(ms.Load()) }, time.UTC)
	ctx := c.ctx
	const acct = "telegram:fixture"
	profile := store.GlobalProfile
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: acct, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	id, _, err := c.Store.EnsureConversation(ctx, "fixture-chat", acct, "dm")
	if err != nil {
		t.Fatal(err)
	}
	cv, err := c.Store.GetConversation(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	add := func(i int) *store.Item {
		t.Helper()
		item := &store.Item{ConversationID: id, AccountID: acct, Kind: "message", NativeID: fmt.Sprint(i), Summary: "Fixture update", TS: ms.Load()}
		if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
		if err := c.enqueueAnalyzerItem(ctx, item, cv, false); err != nil {
			t.Fatal(err)
		}
		return item
	}
	var calls int
	var counts []int
	fail := false
	revoke := false
	fake := analyzerFake(func(_ context.Context, input []analyzerCandidate) ([]analyzerProposal, error) {
		calls++
		counts = append(counts, len(input))
		if fail {
			return nil, errors.New("synthetic inference interruption")
		}
		if revoke {
			setAnalyzerEnabledForTest(t, ctx, c.Store, profile, false)
		}
		proposals := make([]analyzerProposal, len(input))
		for i, r := range input {
			proposals[i] = analyzerProposal{Ref: r.Ref, Decision: "create", Title: "Fixture follow-up"}
		}
		return proposals, nil
	})
	run := func(elapsed time.Duration) error {
		t.Helper()
		ms.Store(base.Add(elapsed).UnixMilli())
		return c.runAnalyzerOpportunity(ctx, profile, fake)
	}
	mustRun := func(elapsed time.Duration) {
		t.Helper()
		if err := run(elapsed); err != nil {
			t.Fatal(err)
		}
	}
	setAnalyzerEnabledForTest(t, ctx, c.Store, profile, false)
	if item := add(0); item.ID == 0 {
		t.Fatal("fixture insert failed")
	}
	mustRun(time.Minute)
	if calls != 0 {
		t.Fatal("disabled scope invoked inference")
	}
	ms.Store(base.UnixMilli())
	setAnalyzerEnabledForTest(t, ctx, c.Store, profile, true)
	var first *store.Item
	for i := 1; i <= 21; i++ {
		item := add(i)
		if i == 1 {
			first = item
		}
	}
	ms.Store(base.Add(2 * time.Second).UnixMilli())
	add(22)
	mustRun(4 * time.Second)
	if calls != 0 {
		t.Fatal("quiet debounce was ignored")
	}
	fail = true
	if err := run(5 * time.Second); err == nil || calls != 1 || counts[0] != 20 {
		t.Fatalf("first opportunity: %v %v", err, counts)
	}
	fail = false
	mustRun(6 * time.Second)
	if calls != 1 {
		t.Fatal("retried in the same opportunity")
	}
	mustRun(125 * time.Second)
	mustRun(365 * time.Second)
	if calls != 3 || counts[1] != 20 || counts[2] != 2 {
		t.Fatalf("retry/overflow: %v", counts)
	}
	var staged int
	if err := c.Store.DB.QueryRow(`SELECT count(*) FROM most_analyzer_ref WHERE pending=0 AND proposal<>''`).Scan(&staged); err != nil || staged != 22 {
		t.Fatalf("checkpointed proposals: %d %v", staged, err)
	}

	if err := c.enqueueAnalyzerItem(ctx, first, cv, false); err != nil {
		t.Fatal(err)
	}
	mustRun(395 * time.Second)
	if calls != 3 {
		t.Fatal("a completed revision replayed")
	}
	add(23)
	revoke = true
	mustRun(845 * time.Second)
	var refs int
	if err := c.Store.DB.QueryRow(`SELECT count(*) FROM most_analyzer_ref`).Scan(&refs); err != nil || refs != 22 || calls != 4 {
		t.Fatalf("stale revision survived revocation: refs=%d calls=%d err=%v", refs, calls, err)
	}
	setAnalyzerEnabledForTest(t, ctx, c.Store, profile, true)
	target, err := c.Store.SaveInboxFollowup(ctx, profile, store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{
		Title: "Manual goal", Status: "open", Sources: []store.InboxFollowupSource{{ConversationID: id, AccountID: acct, ChatNativeID: cv.NativeID}},
	}}, ms.Load(), "Created follow-up")
	if err != nil {
		t.Fatal(err)
	}
	add(24)
	ms.Store(base.Add(875 * time.Second).UnixMilli())
	err = c.runAnalyzerOpportunity(ctx, profile, analyzerFake(func(_ context.Context, input []analyzerCandidate) ([]analyzerProposal, error) {
		changed := target
		changed.Progress = "Manual progress"
		if _, err := c.Store.SaveInboxFollowup(ctx, profile, changed, ms.Load(), "Updated progress"); err != nil {
			return nil, err
		}
		return []analyzerProposal{{Ref: input[0].Ref, Decision: "update", FollowupID: target.ID, Revision: target.Revision, Progress: "Stale suggestion", NextAction: "Collect the fixture"}}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Store.DB.QueryRow(`SELECT count(*) FROM most_analyzer_ref WHERE proposal<>'' OR pending=1`).Scan(&refs); err != nil || refs != 22 {
		t.Fatalf("stale manual target staged a proposal: %d %v", refs, err)
	}

}

func TestBoundedAnalyzerArrivalMakesProgressAfterDeadline(t *testing.T) {
	var ms atomic.Int64
	base := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
	ms.Store(base.UnixMilli())
	c, _ := newBareCoreWith(t, func() time.Time { return time.UnixMilli(ms.Load()) }, time.UTC)
	ctx, profile := c.ctx, store.GlobalProfile
	const account = "signal:fixture"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "chat", Network: "signal"}); err != nil {
		t.Fatal(err)
	}
	id, _, err := c.Store.EnsureConversation(ctx, "fixture-bounded", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := c.Store.GetConversation(ctx, id)
	if err != nil || conversation == nil {
		t.Fatalf("fixture conversation: %v", err)
	}
	var items []int64
	for i, text := range []string{"The first fictional update", "Please collect the fictional parcel", "The third fictional update", ""} {
		item := &store.Item{ConversationID: id, AccountID: account, Kind: "message", NativeID: fmt.Sprint(i), Summary: text, TS: ms.Load()}
		if _, err := c.Store.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
		if err := c.enqueueAnalyzerItem(ctx, item, conversation, false); err != nil {
			t.Fatal(err)
		}
		items = append(items, item.ID)
	}
	calls := 0
	runtime := analyzerRuntimeEngine{analyzerTextFixture{
		count: func(context.Context, string) (int, int, error) { return 301, 3072, nil },
		generate: func(_ context.Context, prompt string, _ int) (string, error) {
			if calls >= 2 {
				t.Fatal("unexpected duplicate generation")
			}
			ref := items[calls]
			_, evidence, found := strings.Cut(prompt, "Evidence rows:\n")
			var actual []analyzerCandidate
			if !found || json.Unmarshal([]byte(evidence), &actual) != nil || len(actual) != 1 || actual[0].Ref != ref {
				t.Fatalf("dispatch %d did not contain the expected single arrival", calls)
			}
			calls++
			if calls == 1 {
				return "", context.DeadlineExceeded
			}
			return `[{"ref":` + idStr(ref) + `,"decision":"create","title":"Collect the fixture"}]`, nil
		},
	}}
	ms.Store(base.Add(5 * time.Second).UnixMilli())
	if err := c.runAnalyzerOpportunity(ctx, profile, runtime); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("initial deadline: %v", err)
	}
	if reviews, err := c.readAnalyzerReviews(ctx, profile); err != nil || len(reviews) != 0 {
		t.Fatalf("timed-out call staged a proposal: %d, %v", len(reviews), err)
	}
	if err := c.runAnalyzerOpportunity(ctx, profile, runtime); err != nil || calls != 1 {
		t.Fatalf("immediate retry bypassed pacing: %d, %v", calls, err)
	}
	ms.Store(base.Add(2*time.Minute + 5*time.Second).UnixMilli())
	if err := c.runAnalyzerOpportunity(ctx, profile, runtime); err != nil || calls != 2 {
		t.Fatalf("successor opportunity: %d, %v", calls, err)
	}
	if reviews, err := c.readAnalyzerReviews(ctx, profile); err != nil || len(reviews) != 1 || reviews[0].ItemID != items[1] {
		t.Fatalf("successful call did not stage its exact source: %+v, %v", reviews, err)
	}
	if rows, err := c.Store.InboxFollowups(ctx, profile, false, "", 0, 0, 10); err != nil || len(rows) != 0 {
		t.Fatalf("inference alone created a Follow-up: %d, %v", len(rows), err)
	}
	queue, err := c.Store.AnalyzerQueue(ctx, profile)
	if err != nil || len(queue.Refs) != 2 || queue.Refs[0].ItemID != items[0] || queue.Refs[1].ItemID != items[2] {
		t.Fatalf("queue lost a timed-out/skipped ref or retained a terminal check: %+v, %v", queue, err)
	}
}

func TestAnalyzerTypedProposalRejectsUnboundOutput(t *testing.T) {
	input := []analyzerCandidate{{Ref: 1, Excerpt: "Fixture"}}
	for _, p := range []analyzerProposal{
		{Ref: 2, Decision: "noop"}, {Ref: 1, Decision: "send"}, {Ref: 1, Decision: "update", FollowupID: 7}, {Ref: 1, Decision: "noop", Title: "not allowed"},
	} {
		if _, err := validateAnalyzerProposals(input, []analyzerProposal{p}); err == nil {
			t.Fatalf("accepted %+v", p)
		}
	}
}

func TestAnalyzerExactLinkPolicy(t *testing.T) {
	target := &analyzerTarget{ID: 19, Revision: 2}
	create := analyzerProposal{Ref: 7, Decision: "create", Title: "Find a computer"}
	update := analyzerProposal{Ref: 7, Decision: "update", FollowupID: 19, Revision: 2, Progress: "Pickup available", NextAction: "Collect the fixture"}
	review := analyzerProposal{Ref: 7, Decision: "review", Title: "Which purchase?"}
	noop := analyzerProposal{Ref: 7, Decision: "noop"}
	for _, tc := range []struct {
		name string
		in   analyzerCandidate
		out  analyzerProposal
		want bool
	}{
		{"new_goal", analyzerCandidate{Ref: 7}, create, true},
		{"linked_duplicate", analyzerCandidate{Ref: 7, Target: target}, create, false},
		{"exact_update", analyzerCandidate{Ref: 7, Target: target}, update, true},
		{"ambiguous_duplicate", analyzerCandidate{Ref: 7, Ambiguous: true}, create, false},
		{"ambiguous_update", analyzerCandidate{Ref: 7, Ambiguous: true}, update, false},
		{"ambiguous_review", analyzerCandidate{Ref: 7, Ambiguous: true}, review, true},
		{"ambiguous_abstain", analyzerCandidate{Ref: 7, Ambiguous: true}, noop, true},
		{"untrusted_send", analyzerCandidate{Ref: 7}, analyzerProposal{Ref: 7, Decision: "send"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validateAnalyzerProposals([]analyzerCandidate{tc.in}, []analyzerProposal{tc.out})
			if (err == nil) != tc.want {
				t.Fatalf("validation error %v, wanted acceptance %t", err, tc.want)
			}
		})
	}
}

func TestAnalyzerRechecksExactLinkBeforeStagingOrAccepting(t *testing.T) {
	f := newMCPFixture(t)
	ctx, profile := f.c.ctx, store.GlobalProfile
	cv, err := f.s.GetConversation(ctx, f.signal)
	if err != nil || cv == nil {
		t.Fatalf("fixture chat: %v", err)
	}
	item := &store.Item{ConversationID: cv.ID, AccountID: cv.AccountID, Kind: "message", NativeID: "new-link", Summary: "Fictional pickup", TS: 1000}
	if _, err := f.s.InsertItem(ctx, item, false); err != nil {
		t.Fatal(err)
	}
	create := analyzerProposal{Ref: item.ID, Decision: "create", Title: "Find a computer"}
	check := func(p analyzerProposal, want bool) {
		t.Helper()
		ok, err := analyzerTargetCurrent(ctx, f.s, profile, p, item)
		if ok != want || err != nil {
			t.Fatalf("decision %s: got %t %v, want %t", p.Decision, ok, err, want)
		}
	}
	save := func(src store.InboxFollowupSource) store.InboxFollowup {
		t.Helper()
		followup, err := f.s.SaveInboxFollowup(ctx, profile, store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{
			Title: "Fixture", Status: "open", Sources: []store.InboxFollowupSource{src},
		}}, 1000, "Fixture")
		if err != nil {
			t.Fatal(err)
		}
		return followup
	}
	check(create, true)
	exact := store.InboxFollowupSource{ConversationID: cv.ID, AccountID: cv.AccountID, ChatNativeID: cv.NativeID}
	wrongAccount := exact
	wrongAccount.AccountID = "unrelated"
	save(wrongAccount)
	check(create, true)
	first := save(exact)
	check(create, false)
	update := analyzerProposal{Ref: item.ID, Decision: "update", FollowupID: first.ID, Revision: first.Revision, Progress: "Pickup available", NextAction: "Collect the fixture"}
	check(update, true)
	save(exact)
	check(create, false)
	check(update, false)
	target, ambiguous, err := findAnalyzerTarget(ctx, f.s, profile, item)
	if target != nil || !ambiguous || err != nil {
		t.Fatalf("multiple matches exposed a target: %v %t %v", target, ambiguous, err)
	}
}
