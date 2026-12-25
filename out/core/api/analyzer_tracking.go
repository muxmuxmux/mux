package api

import (
	"context"
	"strings"
	"time"

	"most/core/sources/gmail"
	"most/core/store"
	trk "most/core/tracking"
)

type analyzerTrackingBinding struct {
	Revision string          `json:"revision"`
	Fact     trk.MissingFact `json:"fact"`
}

type analyzerTrackingObservation struct {
	Kind     string          `json:"kind"`
	Detected []string        `json:"detected"`
	Status   string          `json:"status,omitempty"`
	Missing  trk.MissingFact `json:"missing"`
	Current  string          `json:"current,omitempty"`
	binding  analyzerTrackingBinding
}

func (c *Core) analyzerTrackingObservation(ctx context.Context, reader *store.Store, members *store.Membership, profile string, item *store.Item) (*analyzerTrackingObservation, *store.AnalyzerTrackingEvidence, error) {
	if item.Kind != "email" {
		return nil, nil, nil
	}
	p, err := gmail.DecodePayload(item.Payload)
	if err != nil || p.Auth == nil || p.AutoReply || p.Unreadable {
		return nil, nil, nil
	}
	loc := c.location()
	sourceTime := time.UnixMilli(item.TS).In(loc)
	var kind string
	var fact *trk.MissingFact
	for _, candidateKind := range []string{trk.KindFlight, trk.KindDelivery} {
		if candidate := trk.MissingReviewedFact(trk.Details{Kind: candidateKind}, p.Text, sourceTime); candidate != nil {
			if fact != nil {
				return nil, nil, nil
			}
			kind, fact = candidateKind, candidate
		}
	}
	if fact == nil {
		return nil, nil, nil
	}
	chat, err := reader.GetConversation(ctx, item.ConversationID)
	if err != nil || chat == nil || chat.AccountID != item.AccountID || !p.Auth.Authenticated(chat.Network, p.From.Addr) {
		return nil, nil, err
	}
	evidence, err := reader.AnalyzerTrackingEvidence(ctx, members, profile, item)
	if err != nil || evidence == nil || evidence.Card.Kind != kind {
		return nil, nil, err
	}
	finding, valid := fact.Finding(kind, loc)
	if !valid || trk.HasReviewedField(evidence.Automatic.Details) {
		return nil, nil, nil
	}
	current := evidence.Card
	var previous string
	if !trk.FillReviewedFact(&current, finding) {
		if chat.Network != gmail.Network || p.GmMsgID == "" || item.TS > c.now().UnixMilli() || !trk.HasReviewedField(current) {
			return nil, nil, nil
		}
		originals, err := reader.FindAnalyzerTrackingCorrection(ctx, evidence, item)
		if err != nil || len(originals) == 0 {
			return nil, nil, err
		}
		prior, err := gmail.DecodePayload(originals[0].Payload)
		if err != nil || !authenticatedTrackingMail(prior, chat.Network) || prior.GmMsgID == p.GmMsgID ||
			!p.AttachmentSource.AppendedAfter(prior.AttachmentSource) ||
			!strings.EqualFold(strings.TrimSpace(p.From.Addr), strings.TrimSpace(prior.From.Addr)) {
			return nil, nil, nil
		}
		seenMessages := map[string]bool{p.GmMsgID: true, prior.GmMsgID: true}
		seenUIDs := map[uint32]bool{p.AttachmentSource.UID: true, prior.AttachmentSource.UID: true}
		for _, original := range originals[1:] {
			other, err := gmail.DecodePayload(original.Payload)
			if err != nil || !authenticatedTrackingMail(other, chat.Network) ||
				!prior.AttachmentSource.AppendedAfter(other.AttachmentSource) ||
				seenMessages[other.GmMsgID] || seenUIDs[other.AttachmentSource.UID] {
				return nil, nil, nil
			}
			seenMessages[other.GmMsgID], seenUIDs[other.AttachmentSource.UID] = true, true
		}
		trk.Settle(&current, c.now())
		finding.ReviewAfter = evidence.Previous
		if !trk.ApplyReviewedCorrection(&current, finding, *evidence.Previous, item.TS) {
			return nil, nil, nil
		}
		previous = evidence.Previous.Value
	}
	detected := []string{"tracking_identity"}
	if evidence.Automatic.Status != "" {
		detected = append(detected, "status")
	}
	return &analyzerTrackingObservation{Kind: evidence.Card.Kind, Detected: detected, Status: evidence.Card.Status, Missing: *fact,
		Current: previous, binding: analyzerTrackingBinding{Revision: evidence.Revision, Fact: *fact}}, evidence, nil
}

func authenticatedTrackingMail(p *gmail.Payload, network string) bool {
	return p.GmMsgID != "" && p.Auth != nil && !p.AutoReply && !p.Unreadable && p.Auth.Authenticated(network, p.From.Addr)
}

func (c *Core) currentAnalyzerTracking(ctx context.Context, reader *store.Store, members *store.Membership, profile string, proposal analyzerProposal, item *store.Item) (*store.AnalyzerTrackingEvidence, error) {
	if proposal.Tracking == nil {
		return nil, nil
	}
	current, evidence, err := c.analyzerTrackingObservation(ctx, reader, members, profile, item)
	if err != nil || current == nil || current.binding != *proposal.Tracking {
		return nil, err
	}
	return evidence, nil
}
