package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"most/core/store"
)

type analyzerResolution struct {
	Followup      *inboxFollowupView `json:"followup,omitempty"`
	Clarification string             `json:"clarification,omitempty"`
}

func analyzerReviewRevision(profile string, generation int64, r store.AnalyzerReview) string {
	wire, _ := json.Marshal([]any{profile, generation, r.Ref.ItemID, r.Ref.ConversationID, r.Ref.Fingerprint, r.TS, r.Proposal})
	hash := sha256.Sum256(wire)
	return hex.EncodeToString(hash[:])
}

var errAnalyzerClarify = errors.New("Analyzer resolution needs clarification")

func (c *Core) resolveAnalyzerReview(ctx context.Context, profile string, request analyzerReadbackParams) (analyzerResolution, error) {
	var out analyzerResolution
	if request.Profile == "" || request.ItemID <= 0 || len(request.ReviewRevision) != 64 {
		return out, errors.New("provide the active profile, review item and revision")
	}
	text := strings.TrimSpace(request.Text)
	command := strings.ToLower(text)
	custom := strings.HasPrefix(command, "create:")
	if command != "accept" && command != "dismiss" && !custom {
		out.Clarification = "Say accept, dismiss, or create: followed by a title."
		return out, nil
	}
	title := ""
	if custom {
		title = strings.TrimSpace(text[len("create:"):])
		if title == "" || utf8.RuneCountInString(title) > 200 {
			out.Clarification = "Enter a title of up to 200 characters."
			return out, nil
		}
	}

	c.mu.Lock()
	if c.settings.Incognito {
		c.mu.Unlock()
		return out, errInboxFollowupSource
	}
	var trackingApplied bool
	saved, err := c.Store.ConsumeAnalyzerReview(ctx, profile, request.ItemID, c.now().UnixMilli(),
		func(reader *store.Store, r store.AnalyzerReview, generation int64) (*store.InboxFollowup, string, error) {
			if analyzerReviewRevision(profile, generation, r) != request.ReviewRevision {
				return nil, "", store.ErrAnalyzerReviewChanged
			}
			members, err := reader.LoadMembership(ctx)
			if err != nil {
				return nil, "", err
			}
			item, err := analyzerCurrentItem(ctx, reader, profile, members, r.Ref)
			if err != nil {
				return nil, "", err
			}
			if item == nil {
				return nil, "", errInboxFollowupSource
			}
			var proposal analyzerProposal
			if json.Unmarshal([]byte(r.Proposal), &proposal) != nil || proposal.Decision == "noop" {
				return nil, "", store.ErrAnalyzerReviewChanged
			}
			if proposal.Ref != item.ID || !validAnalyzerProposalFields(proposal) {
				return nil, "", store.ErrAnalyzerReviewChanged
			}
			if command == "dismiss" {
				return nil, "", nil
			}
			if proposal.Decision == "tracking_update" {
				if command != "accept" {
					out.Clarification = "Use accept or dismiss for this Tracking review."
					return nil, "", errAnalyzerClarify
				}
				evidence, err := c.currentAnalyzerTracking(ctx, reader, members, profile, proposal, item)
				if err != nil {
					return nil, "", err
				}
				if evidence == nil {
					return nil, "", store.ErrAnalyzerReviewChanged
				}
				if err := reader.ApplyAnalyzerTrackingFact(ctx, *evidence, item, proposal.Tracking.Fact, c.location(), c.now().UnixMilli()); err != nil {
					return nil, "", err
				}
				trackingApplied = true
				return nil, "Accepted Tracking update", nil
			}
			if proposal.Decision == "review" && !custom {
				return nil, "", errAnalyzerClarify
			}
			if custom && proposal.Decision == "update" {
				return nil, "", errAnalyzerClarify
			}
			allowed, err := analyzerTargetCurrent(ctx, reader, profile, proposal, item)
			if err != nil {
				return nil, "", err
			}
			if !allowed {
				return nil, "", store.ErrAnalyzerReviewChanged
			}
			cv, err := reader.GetConversation(ctx, item.ConversationID)
			if err != nil {
				return nil, "", err
			}
			if cv == nil {
				return nil, "", errInboxFollowupSource
			}
			ref := store.InboxFollowupSource{ConversationID: cv.ID, AccountID: cv.AccountID, ChatNativeID: cv.NativeID, ItemID: item.ID, ItemNativeID: item.NativeID}
			if proposal.Decision == "update" {
				f, err := reader.InboxFollowup(ctx, profile, proposal.FollowupID)
				if err != nil {
					return nil, "", err
				}
				f.Progress = proposal.Progress
				f.NextAction = proposal.NextAction
				if !slices.Contains(f.Sources, ref) {
					if len(f.Sources) >= 32 {
						return nil, "", errors.New("detach an existing source before accepting this review")
					}
					f.Sources = append(f.Sources, ref)
				}
				return &f, "Accepted Analyzer update", nil
			}
			if !custom {
				title = proposal.Title
			}
			f := store.InboxFollowup{InboxFollowupState: store.InboxFollowupState{
				Title: title, Status: "open", Sources: []store.InboxFollowupSource{ref},
			}}
			if !custom {
				f.Progress = proposal.Progress
			}
			return &f, "Created from Analyzer review", nil
		})
	c.mu.Unlock()
	if errors.Is(err, errAnalyzerClarify) {
		if out.Clarification == "" {
			out.Clarification = "Use create: followed by a title for an ambiguous review, or accept the proposed update."
		}
		return out, nil
	}
	if err != nil {
		return out, err
	}
	c.publish(map[string]any{"type": "analyzer.changed", "profile_id": profile})
	if trackingApplied {
		c.publish(map[string]any{"type": "tracking.changed"})
		c.publish(map[string]any{"type": "hub.changed"})
	}
	if saved == nil {
		return out, c.checkCompareProfile(ctx, profile)
	}
	c.publish(map[string]any{"type": "followups.changed", "profile_id": profile, "id": saved.ID})
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return out, err
	}
	view, err := c.followupView(ctx, members, profile, *saved, true)
	if err != nil {
		return out, err
	}
	out.Followup = &view
	return out, c.checkCompareProfile(ctx, profile)
}
