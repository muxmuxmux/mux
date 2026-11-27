package store

import (
	"context"
	"encoding/json"
	"slices"
)

const emailAvatarLimit = 4

// EmailAvatarMembers projects the visible From, To and Cc identities already stored for the
// supplied email conversations. Its callers select the exact conversations in the active profile.
func (s *Store) EmailAvatarMembers(ctx context.Context, conversationIDs []int64, profileID string) (map[int64][]AvatarMember, error) {
	out := map[int64][]AvatarMember{}
	if len(conversationIDs) == 0 {
		return out, nil
	}
	accounts, all, err := s.ProfileAccounts(ctx, profileID)
	if err != nil {
		return nil, err
	}
	allowed, err := json.Marshal(accounts)
	if err != nil {
		return nil, err
	}
	for batch := range slices.Chunk(conversationIDs, 400) {
		args := []any{all, all, string(allowed)}
		for _, id := range batch {
			args = append(args, id)
		}
		members, err := s.avatarMembers(ctx, `
			SELECT c.id, COALESCE(p.id, -i.id),
				COALESCE(CASE WHEN ? THEN NULLIF(p.display_name, '') END, NULLIF(i.display_name, ''), i.native_id),
				COALESCE(CASE WHEN ? THEN NULLIF(p.avatar, '') END, NULLIF(i.avatar, ''),
					(SELECT card.avatar FROM most_person_identity links
					 JOIN most_identity card ON card.id = links.identity_id
					 WHERE links.person_id = p.id AND card.avatar <> '' AND
						(card.network IN ('androidcontacts', 'maccontacts', 'qrcontacts') OR EXISTS (
							SELECT 1 FROM most_identity_source src JOIN json_each(?) acc ON acc.key = src.account_id
							WHERE src.identity_id = card.id AND src.origin NOT IN ('search', 'lookup')
						))
					 ORDER BY card.network NOT IN ('androidcontacts', 'maccontacts', 'qrcontacts'), card.id LIMIT 1), '')
			FROM most_conversation c
			JOIN most_item it ON it.conversation_id = c.id AND it.account_id = c.account_id
			JOIN most_item_identity ii ON ii.item_id = it.id AND ii.role IN ('from', 'to', 'cc')
			JOIN most_identity i ON i.id = ii.identity_id
			JOIN most_account a ON a.id = c.account_id
			LEFT JOIN most_person_identity pi ON pi.identity_id = i.id
			LEFT JOIN most_person p ON p.id = pi.person_id
			WHERE c.kind = 'email_thread' AND c.id IN (`+placeholders(len(batch))+`)
				AND it.kind = 'email' AND it.redacted = 0 AND it.relation_type = ''
				AND NOT (it.from_me = 1 AND ii.role = 'from')
				AND COALESCE(p.is_self, 0) = 0 AND LOWER(i.native_id) <> LOWER(TRIM(a.remote_name))
				AND NOT EXISTS (SELECT 1 FROM most_self_identity self
					WHERE self.network = i.network AND self.native_id = i.native_id AND self.state = 'mine')
			GROUP BY c.id, i.id
			ORDER BY c.id, MAX(it.ts) DESC, i.id`, args...)
		if err != nil {
			return nil, err
		}
		for id, candidates := range members {
			var roster []AvatarMember
			for _, candidate := range candidates {
				if i := slices.IndexFunc(roster, func(member AvatarMember) bool { return member.PersonID == candidate.PersonID }); i >= 0 {
					if roster[i].Avatar == "" && candidate.Avatar != "" {
						roster[i].Avatar = candidate.Avatar
					}
				} else if len(roster) < emailAvatarLimit {
					roster = append(roster, candidate)
				}
			}
			out[id] = roster
		}
	}
	return out, nil
}
