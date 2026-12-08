package people

import (
	"context"
	"encoding/json"
	"net/mail"
	"slices"

	"most/core/store"
)

type contactReview struct {
	first, second []Ref
	origin        string
	keepOpen      bool
	local         bool
}

func reviewSides(kind string, args OpArgs) (first, second []Ref) {
	switch kind {
	case OpMerge:
		return args.Identities, args.Identities
	case OpSplit:
		return args.Off, args.From
	case OpDismiss:
		return args.A, args.B
	default:
		return nil, nil
	}
}

// Archived decisions affect only suggestion views for the chosen destination.
// Exact references are compared with current endpoints, never with display names
// or with another installation's numeric IDs.
func (e *Engine) filterArchivedReviews(ctx context.Context, profile string, suggestions []*Suggestion) ([]*Suggestion, error) {
	if len(suggestions) == 0 {
		return suggestions, nil
	}
	if profile == "" || profile == store.EverythingProfile {
		profile = store.GlobalProfile
	}
	rows, err := e.s.DB.QueryContext(ctx, `
		WITH imported AS (
			SELECT d.op_id,d.ts,d.kind,d.args,coalesce(o.origin,d.archive_id) AS origin
			FROM most_archive_contact_decision d
			JOIN most_current_archive a ON a.id=d.archive_id
			LEFT JOIN most_archive_origin o ON o.archive_id=d.archive_id
			WHERE a.profile_id=?
		)
		SELECT kind,args,origin FROM (
			SELECT * FROM imported
			UNION ALL
			SELECT op_id,ts,kind,args,'' FROM most_merge_op
				WHERE EXISTS(SELECT 1 FROM imported) AND kind IN ('merge','split','dismiss')
			UNION ALL
			SELECT op_id,0,kind,args,'' FROM most_contact_review_undo
				WHERE EXISTS(SELECT 1 FROM imported)
		) ORDER BY ts DESC,op_id DESC,origin`, profile)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byRef := make(map[Ref][]*contactReview)
	for rows.Next() {
		var kind, raw, origin string
		if err = rows.Scan(&kind, &raw, &origin); err != nil {
			return nil, err
		}
		var args OpArgs
		if json.Unmarshal([]byte(raw), &args) != nil {
			continue
		}
		first, second := reviewSides(kind, args)
		review := &contactReview{first, second, origin, kind == OpSplit, origin == ""}
		for _, side := range [][]Ref{first, second} {
			for _, ref := range side {
				byRef[ref] = append(byRef[ref], review)
			}
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(byRef) == 0 {
		return suggestions, nil
	}
	kept := make([]*Suggestion, 0, len(suggestions))
	for _, suggestion := range suggestions {
		if !archivedReviewHides(suggestion, byRef) {
			kept = append(kept, suggestion)
		}
	}
	return kept, nil
}

// Incoming mail providers store the canonical mailbox as their native identity.
// Match the exact provider and address; address-key equivalence would also
// match aliases that the original review never included.
func portableArchiveReviewRef(ref Ref) bool {
	switch ref.Network {
	case "gmail", "outlook", "imap", "pop3":
		address, err := mail.ParseAddress(ref.NativeID)
		return err == nil && address.Address == ref.NativeID && NormalizeEmail(ref.NativeID) == ref.NativeID
	default:
		return store.PortableLiveContactIdentity(ref.Network)
	}
}

func archivedReviewHides(suggestion *Suggestion, byRef map[Ref][]*contactReview) bool {
	// Each ref list is newest first. Compare the same exact endpoint pair
	// across revisions. Independent origins with conflicting evidence fail open.
	for _, left := range suggestion.refsA {
		if !portableArchiveReviewRef(left) || len(byRef[left]) == 0 {
			continue
		}
		for _, right := range suggestion.refsB {
			if !portableArchiveReviewRef(right) || left == right || len(byRef[right]) == 0 {
				continue
			}
			origins := map[string]bool{}
			local := false
			for _, review := range byRef[left] {
				if !(slices.Contains(review.first, left) && slices.Contains(review.second, right) ||
					slices.Contains(review.second, left) && slices.Contains(review.first, right)) {
					continue
				}
				if review.local {
					local = true
					break
				}
				if _, exists := origins[review.origin]; !exists {
					origins[review.origin] = review.keepOpen
				}
			}
			if local || len(origins) == 0 {
				continue
			}
			keepOpen := false
			for _, split := range origins {
				keepOpen = keepOpen || split
			}
			if !keepOpen {
				return true
			}
		}
	}
	return false
}
