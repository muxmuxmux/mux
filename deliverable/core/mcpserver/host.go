package mcpserver

import (
	"context"
	"errors"

	tb "most/core/toolbroker"
)

// Proposals lists a client's proposals for its chat's approval cards.
func (s *Server) Proposals(clientID string) []*ProposalView {
	s.mu.Lock()
	ss := s.sessions[clientID]
	s.mu.Unlock()
	out := []*ProposalView{}
	if ss == nil {
		return out
	}
	for _, p := range s.broker.Proposals(ss.p.SessionKey()) {
		out = append(out, proposalView(p))
	}
	return out
}

// ApproveProposal is the user's fresh approval in a client's chat. It mints the single-use
// approval and runs the action through the tool's trusted Execute path.
func (s *Server) ApproveProposal(ctx context.Context, operationID string) (*tb.Result, error) {
	p, ok := s.broker.Proposal(operationID)
	if !ok || p.Source != tb.SourceMCPClient {
		return nil, errors.New("no such proposal")
	}
	ref, err := s.broker.Approve(operationID)
	if err != nil {
		return nil, err
	}
	return s.broker.ExecuteApproved(ctx, ref), nil
}

// DeclineProposal is the user's decline in a client's chat.
func (s *Server) DeclineProposal(operationID string) error {
	p, ok := s.broker.Proposal(operationID)
	if !ok || p.Source != tb.SourceMCPClient {
		return errors.New("no such proposal")
	}
	return s.broker.Decline(operationID)
}

// Activity pages a client's chat entries, newest first.
func (s *Server) Activity(ctx context.Context, clientID string, before int64, limit int) ([]*Entry, error) {
	return s.db.Entries(ctx, clientID, before, limit)
}

// ClearActivity clears a client's chat.
func (s *Server) ClearActivity(ctx context.Context, clientID string) error {
	return s.db.ClearEntries(ctx, clientID)
}

// Audit returns MCP audit entries, newest last.
func (s *Server) Audit() []tb.AuditEntry {
	if s.auditR == nil {
		return nil
	}
	var out []tb.AuditEntry
	for _, e := range s.auditR.Entries("") {
		if e.Source == tb.SourceMCPClient {
			out = append(out, e)
		}
	}
	return out
}

// ClearAudit clears the audit.
func (s *Server) ClearAudit(ctx context.Context) error {
	if s.auditR != nil {
		s.auditR.Clear()
	}
	return s.db.clearAudit(ctx)
}
