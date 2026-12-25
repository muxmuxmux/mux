package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"most/core/store"
)

// TestAnalyzerQualityReplay exercises the live candidate builder, model adapter, and
// Activity staging with fictional evidence. An optional export contains only the
// actual prompts and grading metadata for the separate offline native model test.
func TestAnalyzerQualityReplay(t *testing.T) {
	type offlineCase struct {
		Name, Prompt, Decision string
		Ref, Target, Revision  int64
	}
	var offline []offlineCase
	const direct = `{"m.relates_to":{"m.in_reply_to":{"event_id":"$pickup"}}}`
	cases := []struct {
		name, excerpt, payload, want string
		wholeChat, exact             bool
	}{
		{"structured_progress", "The computer will be ready for pickup at 4 today.", direct, "update", false, true},
		{"structured_no_progress", "Thanks. Have a good evening.", direct, "noop", false, true},
		{"unrelated_same_chat", "Thanks. Have a good evening.", "{}", "noop", false, false},
		{"pasted_relation", "Thanks. Have a good evening. " + direct, "{}", "noop", false, false},
		{"explicit_whole_chat_no_progress", "Thanks. Have a good evening.", "{}", "noop", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			replays := []string{tc.want, "create"}
			if tc.want != "update" {
				replays = append(replays, "update")
			}
			for _, replay := range replays {
				t.Run(replay, func(t *testing.T) {
					f := newMCPFixture(t)
					c, profile := f.c, store.GlobalProfile
					ctx := c.ctx
					now := time.Date(2026, 11, 9, 9, 0, 0, 0, time.UTC)
					c.cfg.Now = func() time.Time { return now }
					c.cfg.Location = time.UTC
					cv, err := f.s.GetConversation(ctx, f.signal)
					if err != nil || cv == nil {
						t.Fatalf("fixture chat: %v", err)
					}
					add := func(native, text, payload string) *store.Item {
						t.Helper()
						item := &store.Item{ConversationID: cv.ID, AccountID: cv.AccountID, Kind: "message", NativeID: native, Summary: text, TS: now.UnixMilli(), Payload: json.RawMessage(payload)}
						if _, err := f.s.InsertItem(ctx, item, false); err != nil {
							t.Fatal(err)
						}
						return item
					}
					anchor := add("$pickup", "We agreed I would collect the computer today.", "{}")
					source := store.InboxFollowupSource{ConversationID: cv.ID, AccountID: cv.AccountID, ChatNativeID: cv.NativeID}
					if !tc.wholeChat {
						source.ItemID, source.ItemNativeID = anchor.ID, anchor.NativeID
					}
					followup, err := f.s.SaveInboxFollowup(ctx, profile, store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{
						Title: "Collect the computer", Status: "open", Sources: []store.InboxFollowupSource{source},
					}}, now.UnixMilli(), "Fixture")
					if err != nil {
						t.Fatal(err)
					}
					setAnalyzerEnabledForTest(t, ctx, f.s, profile, true)
					it := add("$latest", tc.excerpt, tc.payload)
					if err := c.enqueueAnalyzerItem(ctx, it, cv, false); err != nil {
						t.Fatal(err)
					}
					target, ambiguous, err := findAnalyzerTarget(ctx, c.reads, profile, it)
					if err != nil || (target != nil) != tc.exact || ambiguous == tc.exact {
						t.Fatalf("trusted target or ambiguity mismatch: exact=%t ambiguous=%t err=%v", target != nil, ambiguous, err)
					}
					now = now.Add(30 * time.Second)
					calls := 0
					engine := analyzerRuntimeEngine{analyzerTextFixture{
						count: func(context.Context, string) (int, int, error) { return 200, 3072, nil },
						generate: func(_ context.Context, prompt string, _ int) (string, error) {
							calls++
							if replay == tc.want {
								offline = append(offline, offlineCase{tc.name, prompt, tc.want, it.ID, followup.ID, followup.Revision})
							}
							p := analyzerProposal{Ref: it.ID, Decision: replay}
							switch replay {
							case "update":
								p.FollowupID, p.Revision, p.Progress, p.NextAction = followup.ID, followup.Revision, "Pickup at 4 today", "Collect the computer at 4"
							case "create":
								p.Title = "Duplicate computer pickup"
							}
							raw, err := json.Marshal([]analyzerProposal{p})
							return string(raw), err
						},
					}}
					err = c.runAnalyzerOpportunity(ctx, profile, engine)
					phase := "noop"
					switch {
					case replay == "create" || replay == "update" && !tc.exact:
						phase = "rejected"
						if !errors.Is(err, errAnalyzerIneligibleDecision) {
							t.Fatalf("want ineligible model action, got %v", err)
						}
					case replay == "update":
						phase = "proposal"
					}
					if calls != 1 || phase != "rejected" && err != nil {
						t.Fatalf("fake inference calls=%d err=%v", calls, err)
					}
					activity, err := c.readAnalyzerActivity(ctx, profile)
					if err != nil || len(activity.Entries) == 0 || activity.Entries[0].Phase != phase {
						t.Fatalf("want Activity phase %s, got %+v err=%v", phase, activity, err)
					}
					reviews, err := c.readAnalyzerReviews(ctx, profile)
					if err != nil || (len(reviews) == 1) != (phase == "proposal") {
						t.Fatalf("wrong pending review count: %d err=%v", len(reviews), err)
					}
					saved, err := f.s.InboxFollowup(ctx, profile, followup.ID)
					if err != nil || saved.Revision != followup.Revision {
						t.Fatalf("batch changed committed Follow-up before confirmation: %v", err)
					}
				})
			}
		})
	}
	if path := os.Getenv("MUX_ANALYZER_QUALITY_EXPORT"); path != "" {
		if t.Failed() || len(offline) != len(cases) {
			t.Fatal("no export from incomplete fixture")
		}
		raw, err := json.Marshal(offline)
		if err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, writeErr := fmt.Fprintln(file, string(raw))
		if err := errors.Join(writeErr, file.Close()); err != nil {
			t.Fatal(err)
		}
	}
}
