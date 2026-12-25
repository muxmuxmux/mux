package api

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"most/core/store"
	"most/core/toolbroker"
)

type matterTrackingArgs struct {
	Profile        string `json:"profile_id"`
	ItemID         int64  `json:"source_item_id"`
	ConversationID int64  `json:"conversation_id"`
	LinkID         int64  `json:"tracking_link_id"`
	Revision       string `json:"fact_revision"`
	Query          string `json:"query"`
}

func (c *Core) matterTrackingSource(ctx context.Context, reader *store.Store, members *store.Membership, call *toolbroker.Call, id, conversationID int64) (*store.Item, error) {
	if id <= 0 || conversationID <= 0 {
		return nil, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "provide the exact message and conversation IDs")
	}
	var item *store.Item
	var err error
	if call.Source == toolbroker.SourceMuxAIBackground {
		ref, exact := matterIncomingRef(ctx, id, conversationID)
		if !exact {
			return nil, toolbroker.Errorf(toolbroker.ErrNotFound, "Tracking evidence is unavailable for this turn")
		}
		item, err = analyzerCurrentItem(ctx, reader, call.Profile, members, ref)
	} else {
		item, err = reader.AnalyzerUnredactedItem(ctx, id)
	}
	if err != nil {
		return nil, err
	}
	if item == nil || item.Kind != "email" || item.ConversationID != conversationID || !analyzerInbound(item) {
		return nil, toolbroker.Errorf(toolbroker.ErrNotFound, "Tracking evidence is unavailable")
	}
	conv, err := reader.GetConversation(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	allowed, err := analyzerSourceAllowed(ctx, reader, members, call.Profile, conv)
	if err != nil {
		return nil, err
	}
	if !allowed || conv == nil || !muxAILinkItemMatches(conv, item, item.Kind) || !call.AccountAllowed(conv.Network, conv.AccountID) {
		return nil, toolbroker.Errorf(toolbroker.ErrNotFound, "Tracking evidence is unavailable")
	}
	return item, nil
}

func (c *Core) checkIncomingMatterTrackingLink(ctx context.Context, members *store.Membership, call *toolbroker.Call, linkID int64) error {
	grant, _ := ctx.Value(matterBackgroundKey{}).(matterBackgroundGrant)
	for _, ref := range grant.refs {
		item, err := analyzerCurrentItem(ctx, c.reads, call.Profile, members, ref)
		if err != nil {
			return err
		}
		if item == nil || item.Kind != "email" {
			continue
		}
		evidence, err := c.reads.AnalyzerTrackingEvidence(ctx, members, call.Profile, item)
		if err != nil {
			return err
		}
		if evidence != nil && evidence.WitnessID == linkID {
			return nil
		}
	}
	return toolbroker.Errorf(toolbroker.ErrNotFound, "the Tracking link does not match incoming evidence")
}

func (c *Core) muxFindMatterTracking(ctx context.Context, call *toolbroker.Call) (*toolbroker.Result, error) {
	var args matterTrackingArgs
	if err := call.Decode(&args); err != nil {
		return nil, err
	}
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return nil, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	if args.ItemID == 0 && args.ConversationID == 0 && call.Source == toolbroker.SourceMuxAI {
		if strings.TrimSpace(args.Query) == "" || utf8.RuneCountInString(args.Query) > 128 {
			return nil, toolbroker.Errorf(toolbroker.ErrInvalidArgument, "provide a Tracking query or an exact original email")
		}
		rows, err := c.followupTrackingCandidates(ctx, members, call.Profile, args.Query, 12)
		if err != nil {
			return nil, err
		}
		authorized := make([]inboxFollowupLinkView, 0, len(rows))
		for _, row := range rows {
			ok, err := c.matterLinkAccountAllowed(ctx, members, call, store.InboxFollowupLink{Kind: "tracking", ID: row.ID})
			if err != nil {
				return nil, err
			}
			if ok {
				row.Link = ""
				authorized = append(authorized, row)
			}
		}
		return matterResult(authorized)
	}
	item, err := c.matterTrackingSource(ctx, c.reads, members, call, args.ItemID, args.ConversationID)
	if err != nil {
		return nil, err
	}
	evidence, err := c.reads.AnalyzerTrackingEvidence(ctx, members, call.Profile, item)
	if err != nil {
		return nil, err
	}
	if evidence == nil {
		return matterResult(map[string]bool{"matched": false})
	}
	ok, err := c.matterLinkAccountAllowed(ctx, members, call, store.InboxFollowupLink{Kind: "tracking", ID: evidence.WitnessID})
	if err != nil {
		return nil, err
	}
	if !ok {
		return matterResult(map[string]bool{"matched": false})
	}
	view := map[string]any{"matched": true, "tracking_link_id": evidence.WitnessID, "kind": evidence.Card.Kind,
		"status": evidence.Card.Status, "title": evidence.Title}
	observation, exact, err := c.analyzerTrackingObservation(ctx, c.reads, members, call.Profile, item)
	if err != nil {
		return nil, err
	}
	if observation != nil && exact != nil && exact.Revision == evidence.Revision {
		view["verified_fact"] = observation.Missing
		view["fact_revision"] = evidence.Revision
		view["requires_review"] = exact.Previous != nil
	}
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return nil, err
	}
	return matterResult(view)
}

func (c *Core) verifyMatterTracking(ctx context.Context, reader *store.Store, call *toolbroker.Call, args matterTrackingArgs) (*store.Item, *store.AnalyzerTrackingEvidence, *analyzerTrackingObservation, error) {
	members, err := reader.LoadMembership(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	item, err := c.matterTrackingSource(ctx, reader, members, call, args.ItemID, args.ConversationID)
	if err != nil {
		return nil, nil, nil, err
	}
	observation, evidence, err := c.analyzerTrackingObservation(ctx, reader, members, call.Profile, item)
	if err != nil {
		return nil, nil, nil, err
	}
	if evidence == nil || observation == nil || evidence.WitnessID != args.LinkID || evidence.Revision != args.Revision {
		return nil, nil, nil, toolbroker.Errorf(toolbroker.ErrStaleReview, "verified Tracking evidence changed; look it up again")
	}
	if call.Source == toolbroker.SourceMuxAIBackground && evidence.Previous != nil {
		return nil, nil, nil, toolbroker.Errorf(toolbroker.ErrApprovalRequired, "a confirmed Tracking fact can only be replaced after a review in Mux AI chat")
	}
	return item, evidence, observation, nil
}

func (c *Core) prepareMatterTracking(ctx context.Context, call *toolbroker.Call) (*toolbroker.Review, error) {
	var args matterTrackingArgs
	if err := call.Decode(&args); err != nil {
		return nil, err
	}
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return nil, err
	}
	_, evidence, observation, err := c.verifyMatterTracking(ctx, c.reads, call, args)
	if err != nil {
		return nil, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	ok, err := c.matterLinkAccountAllowed(ctx, members, call, store.InboxFollowupLink{Kind: "tracking", ID: evidence.WitnessID})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, toolbroker.Errorf(toolbroker.ErrNotFound, "Tracking evidence is unavailable")
	}
	detail, err := json.Marshal(map[string]any{"tracking_link_id": evidence.WitnessID, "title": evidence.Title,
		"verified_fact": observation.Missing, "previous": observation.Current})
	if err != nil {
		return nil, err
	}
	return &toolbroker.Review{Summary: "Update Tracking: " + evidence.Title, Detail: detail,
		Binding: evidence.Revision, Conversations: []string{idStr(args.ConversationID)}}, nil
}

func (c *Core) applyMatterTracking(ctx context.Context, call *toolbroker.Call, reviewed *toolbroker.Review) (*toolbroker.Result, error) {
	var args matterTrackingArgs
	if err := call.Decode(&args); err != nil {
		return nil, err
	}
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return nil, err
	}
	var link store.InboxFollowupLink
	err := c.Store.UpdateMatterTracking(ctx, call.Profile, func(reader *store.Store) error {
		item, evidence, observation, err := c.verifyMatterTracking(ctx, reader, call, args)
		if err != nil {
			return err
		}
		if evidence.Revision != reviewed.Binding || !call.Grant.ConversationsAllowed([]string{idStr(args.ConversationID)}) {
			return toolbroker.Errorf(toolbroker.ErrStaleReview, "Tracking evidence changed")
		}
		link = store.InboxFollowupLink{Kind: "tracking", ID: evidence.WitnessID, ConversationID: evidence.ConversationID, Anchor: evidence.Anchor}
		return reader.ApplyAnalyzerTrackingFact(ctx, *evidence, item, observation.Missing, c.location(), c.now().UnixMilli())
	})
	if err != nil {
		return nil, err
	}
	c.publish(map[string]any{"type": "tracking.changed"})
	c.publish(map[string]any{"type": "hub.changed"})
	res, err := matterResult(map[string]any{"tracking_link_id": link.ID, "status": "updated"})
	if key := c.muxAILinkKey(ctx, true); key != nil {
		res.ReceiptSources = []toolbroker.Record{{Kind: "tracking", ProfileID: call.Profile, LocalLink: typedFollowupToken(call.Profile, link).url(key)}}
	}
	return res, err
}
