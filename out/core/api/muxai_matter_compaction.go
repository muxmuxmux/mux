package api

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"most/core/muxai"
	"most/core/store"
	"most/core/toolbroker"
)

const (
	matterCompactionWindow   = 120
	matterCompactionMaxBytes = 96 * 1024
)

func matterHistoryItemID(sequence int64) string {
	return "matter_" + strconv.FormatInt(sequence, 10)
}

type matterCompactionBoundary struct {
	Through       int64  `json:"through_sequence"`
	Provider      string `json:"provider,omitempty"`
	Model         string `json:"model,omitempty"`
	ModelWithheld bool   `json:"model_withheld,omitempty"`
}

func (s *followupTurnSession) matterHistoryCall() *toolbroker.Call {
	return &toolbroker.Call{Profile: s.profile, SessionID: s.turnID, Source: toolbroker.SourceMuxAI,
		Grant: toolbroker.Grant{Profiles: []string{s.profile}, AllAccounts: true}}
}

func (s *followupTurnSession) matterPriorItems(ctx context.Context) ([]muxai.Item, error) {
	c := s.core
	call := s.matterHistoryCall()
	if err := c.checkMatterAccess(ctx, call); err != nil {
		return nil, err
	}
	row, err := c.getScopedFollowup(ctx, s.profile, s.id)
	if err != nil {
		return nil, err
	}
	members, err := c.reads.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	_, rows, err := c.reads.InboxFollowupTimeline(ctx, s.profile, s.id, row.Revision, matterCompactionWindow)
	if err != nil {
		return nil, err
	}
	s.historyRevision = row.Revision
	s.historyLinks = make(map[string][]store.InboxFollowupLink)
	var items []muxai.Item
	var through int64
	for _, entry := range rows {
		if entry.Kind != string(muxai.KindCompaction) || entry.Text == "" {
			continue
		}
		var boundary matterCompactionBoundary
		if json.Unmarshal([]byte(entry.Result), &boundary) != nil || boundary.Through < 1 || boundary.Through >= entry.Sequence {
			continue
		}
		visible, err := c.matterHistoryEntryVisible(ctx, members, call, entry)
		if err != nil {
			return nil, err
		}
		if !visible {
			continue
		}
		// Confirm the covered boundary still names an exact event in this Matter, even if
		// it is older than the recent-message window.
		_, covered, err := c.reads.InboxFollowupTimelineBefore(ctx, s.profile, s.id, row.Revision, boundary.Through+1, 1)
		if err != nil {
			return nil, err
		}
		if len(covered) != 1 || covered[0].Sequence != boundary.Through {
			continue
		}
		through = boundary.Through
		anchor := matterHistoryItemID(through)
		s.historyLinks[anchor] = entry.Links
		// Only the summary reaches the model. The empty anchor binds its covered span and
		// carries the verified union of that span's sources into the next marker.
		items = append(items, muxai.Item{ID: anchor, Kind: muxai.KindEvidence, TS: covered[0].TS},
			muxai.Item{ID: matterHistoryItemID(entry.Sequence), Kind: muxai.KindCompaction, Trust: muxai.TrustModelSummary,
				Text: entry.Text, TS: entry.TS, CoversTo: anchor, Sources: []string{"item:" + anchor},
				Provider: boundary.Provider, Model: boundary.Model, ModelWithheld: boundary.ModelWithheld})
		break
	}
	var tail []muxai.Item
	bytes := 0
	for _, entry := range rows {
		if entry.Sequence <= through || strings.HasPrefix(entry.Operation, s.turnID+":") || strings.TrimSpace(entry.Text) == "" {
			continue
		}
		switch entry.Kind {
		case "user", "assistant", "update":
		default:
			continue
		}
		visible, err := c.matterHistoryEntryVisible(ctx, members, call, entry)
		if err != nil {
			return nil, err
		}
		if !visible {
			continue
		}
		text, err := json.Marshal(matterContextEntry{entry.Sequence, entry.TS, entry.Kind, entry.Text})
		if err != nil {
			return nil, err
		}
		bytes += len(text)
		if bytes > matterCompactionMaxBytes {
			break
		}
		id := matterHistoryItemID(entry.Sequence)
		s.historyLinks[id] = entry.Links
		tail = append(tail, muxai.Item{ID: id, Kind: muxai.KindUser, Trust: muxai.TrustQuotedData, Text: string(text),
			TS: entry.TS, HistoricalTurnStart: entry.Kind == "user"})
	}
	slices.Reverse(tail)
	return append(items, tail...), c.checkMatterAccess(ctx, call)
}

func (s *followupTurnSession) appendMatterCompaction(ctx context.Context, entry store.InboxFollowupEntry, item muxai.Item) error {
	covered, err := strconv.ParseInt(strings.TrimPrefix(item.CoversTo, "matter_"), 10, 64)
	if item.Trust != muxai.TrustModelSummary || err != nil || covered < 1 || len(item.Text) > 16000 || len(item.Sources) == 0 {
		return muxai.ErrCompactionUnavailable
	}
	boundary, err := json.Marshal(matterCompactionBoundary{Through: covered, Provider: item.Provider,
		Model: item.Model, ModelWithheld: item.ModelWithheld})
	if err != nil {
		return err
	}
	entry.Text, entry.Result, entry.Revision = item.Text, string(boundary), s.historyRevision
	seen := make(map[store.InboxFollowupLink]bool)
	for _, ref := range item.Sources {
		links, exists := s.historyLinks[strings.TrimPrefix(ref, "item:")]
		if !exists {
			return muxai.ErrCompactionUnavailable
		}
		for _, link := range links {
			if !seen[link] {
				seen[link] = true
				entry.Links = append(entry.Links, link)
			}
		}
	}
	if len(entry.Links) > store.InboxFollowupEntryLinkLimit {
		return muxai.ErrCompactionUnavailable
	}
	call := s.matterHistoryCall()
	if err := s.core.checkMatterAccess(ctx, call); err != nil {
		return err
	}
	members, err := s.core.reads.LoadMembership(ctx)
	if err != nil {
		return err
	}
	visible, err := s.core.matterHistoryEntryVisible(ctx, members, call, entry)
	if err != nil {
		return err
	}
	if !visible {
		return store.ErrInboxFollowupMissing
	}
	return s.appendEntry(ctx, entry)
}
