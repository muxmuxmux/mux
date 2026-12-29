package store

import (
	"context"
	"strings"
)

// IsGmailHistoryAlias identifies the numeric placeholder mailbox shape in Gmail history.
// The numeric text is not a trusted phone number or a reason to change an exact mail address.
func IsGmailHistoryAlias(address string) bool {
	local, ok := strings.CutSuffix(strings.ToLower(strings.TrimSpace(address)), "@unknown.email")
	if !ok {
		return false
	}
	digits := strings.TrimPrefix(local, "+")
	return len(digits) > 0 && len(digits) <= 17 && strings.Trim(digits, "0123456789") == ""
}

// MailHistoryAliasPersonIDs finds automatically projected, singleton Gmail contacts whose
// only evidence is the history pass. Explicit edits and retained messages make them eligible.
func (s *Store) MailHistoryAliasPersonIDs(ctx context.Context) (map[int64]bool, error) {
	rows, err := s.queryer().QueryContext(ctx, `
		WITH aliases AS (
			SELECT id, native_id, substr(native_id, 1, instr(native_id, '@')-1) AS local
			FROM most_identity WHERE network='gmail' AND lower(native_id) LIKE '%@unknown.email'
		), numeric AS (
			SELECT id, native_id, CASE WHEN substr(local,1,1)='+' THEN substr(local,2) ELSE local END AS digits
			FROM aliases WHERE lower(substr(native_id,instr(native_id,'@')))='@unknown.email'
		)
		SELECT p.id
		FROM numeric i JOIN most_person_identity pi ON pi.identity_id=i.id AND pi.source='auto'
		JOIN most_person p ON p.id=pi.person_id AND p.is_self=0
		WHERE length(i.digits) BETWEEN 1 AND 17 AND i.digits NOT GLOB '*[^0-9]*'
		  AND EXISTS (SELECT 1 FROM most_identity_source src WHERE src.identity_id=i.id
			AND src.origin='email' AND src.relation='correspondent')
		  AND NOT EXISTS (SELECT 1 FROM most_identity_source src WHERE src.identity_id=i.id
			AND (src.origin<>'email' OR src.relation<>'correspondent' OR src.uses>0))
		  AND NOT EXISTS (SELECT 1 FROM most_person_identity m WHERE m.person_id=p.id AND m.identity_id<>i.id)
		  AND NOT EXISTS (SELECT 1 FROM most_identity_key k WHERE k.identity_id=i.id
			AND (k.type<>'email' OR k.value<>i.native_id))
		  AND NOT EXISTS (SELECT 1 FROM most_identity_key k JOIN most_identity member ON member.id=k.identity_id
			WHERE k.type='email' AND k.value=i.native_id AND member.network IN ('maccontacts','androidcontacts','qrcontacts'))
		  AND NOT EXISTS (SELECT 1 FROM most_item it WHERE it.sender_identity_id=i.id)
		  AND NOT EXISTS (SELECT 1 FROM most_item_identity it WHERE it.identity_id=i.id)
		  AND NOT EXISTS (SELECT 1 FROM most_conversation_identity c WHERE c.identity_id=i.id)
		  AND NOT EXISTS (SELECT 1 FROM most_conversation c WHERE c.thread_person_id=p.id)
		  AND NOT EXISTS (SELECT 1 FROM most_archive_person ap WHERE ap.person_id=p.id)
		  AND NOT EXISTS (SELECT 1 FROM most_pref f WHERE f.scope='person:gmail/'||i.native_id AND f.value<>'')
		  AND NOT EXISTS (SELECT 1 FROM most_pin pin WHERE pin.thread_key='person:gmail/'||i.native_id AND pin.pinned=1)
		  AND NOT EXISTS (SELECT 1 FROM most_profile_member pm WHERE pm.member_key='person:gmail/'||i.native_id)
		  AND NOT EXISTS (
			SELECT 1 FROM most_merge_op op JOIN json_tree(CASE WHEN json_valid(op.args) THEN op.args ELSE '{}' END) ref
			WHERE op.kind IN ('merge','split','rename') AND ref.key='native_id' AND ref.value=i.native_id
			  AND json_extract(op.args,ref.path||'.network')='gmail')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
