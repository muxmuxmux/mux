package store

import (
	"context"
	"slices"
)

// AvatarMember is the small, local projection used by group and Blast avatar collages.
type AvatarMember struct {
	PersonID int64  `json:"person_id"`
	Name     string `json:"name"`
	Avatar   string `json:"avatar,omitempty"`
}

// applyGroupAvatarMembers reads the current canonical membership in batches for returned rows
// that need a collage, including every member conversation of a merged group.
func (s *Store) applyGroupAvatarMembers(ctx context.Context, threads []*Thread) error {
	groups := map[int64]*Thread{}
	var ids []any
	for _, t := range threads {
		if t.Kind == "group" && t.ConversationKind == "group" && t.Avatar == "" {
			id := t.GroupID
			if id == 0 {
				id = t.ConversationID
			}
			groups[id] = t
			ids = append(ids, id)
		}
	}
	for batch := range slices.Chunk(ids, 400) {
		members, err := s.avatarMembers(ctx, `
			SELECT DISTINCT COALESCE(c.thread_group_id, c.id) AS avatar_id, p.id, p.display_name, p.avatar
			FROM most_conversation c
			JOIN most_conversation_identity ci ON ci.conversation_id = c.id
			JOIN most_person_identity pi ON pi.identity_id = ci.identity_id
			JOIN most_person p ON p.id = pi.person_id AND p.is_self = 0
			WHERE c.kind = 'group' AND
				(c.thread_group_id IN (`+placeholders(len(batch))+`) OR
				(c.thread_group_id IS NULL AND c.id IN (`+placeholders(len(batch))+`)))
			ORDER BY avatar_id, p.id`, append(slices.Clone(batch), batch...)...)
		if err != nil {
			return err
		}
		for id, group := range members {
			groups[id].AvatarMembers = group
		}
	}
	return nil
}

// BlastAvatarMembers resolves stable saved keys against the current local audience for one Blast,
// or all saved Blasts when blastID is zero. It does not resolve delivery routes or read chat bodies.
func (s *Store) BlastAvatarMembers(ctx context.Context, blastID int64) (map[int64][]AvatarMember, error) {
	audience := "SELECT group_id, thread_key, conversation_key FROM most_blast_member"
	var args []any
	if blastID != 0 {
		audience += " WHERE group_id = ?"
		args = append(args, blastID)
	}
	return s.avatarMembers(ctx, `
		WITH audience AS (`+audience+`),
		person_keys AS (
			SELECT group_id, SUBSTR(thread_key, 8) AS ref FROM audience WHERE thread_key GLOB 'person:*/*'
		),
		conv_keys AS (
			SELECT a.group_id, a.conversation_key, c.id, c.kind, c.thread_kind, c.thread_person_id, c.thread_group_id
			FROM audience a JOIN most_conversation c ON c.native_id = SUBSTR(a.thread_key, 6)
			WHERE a.thread_key GLOB 'conv:*'
		),
		resolved AS (
			SELECT k.group_id, pi.person_id FROM person_keys k
			JOIN most_identity i ON i.network = SUBSTR(k.ref, 1, INSTR(k.ref, '/') - 1)
				AND i.native_id = SUBSTR(k.ref, INSTR(k.ref, '/') + 1)
			JOIN most_person_identity pi ON pi.identity_id = i.id
			UNION
			SELECT group_id, thread_person_id FROM conv_keys WHERE thread_kind = 'person'
			UNION
			SELECT k.group_id, pi.person_id FROM conv_keys k
			JOIN most_conversation c ON (c.id = k.id OR c.thread_group_id = k.thread_group_id)
				AND c.kind = 'group' AND (k.conversation_key = '' OR c.native_id = SUBSTR(k.conversation_key, 6))
			JOIN most_conversation_identity ci ON ci.conversation_id = c.id
			JOIN most_person_identity pi ON pi.identity_id = ci.identity_id
			WHERE k.kind = 'group' AND k.thread_kind = 'group'
		)
		SELECT r.group_id, p.id, p.display_name, p.avatar FROM resolved r
		JOIN most_person p ON p.id = r.person_id AND p.is_self = 0
		ORDER BY r.group_id, p.id`, args...)
}

func (s *Store) avatarMembers(ctx context.Context, query string, args ...any) (map[int64][]AvatarMember, error) {
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]AvatarMember{}
	for rows.Next() {
		var groupID int64
		var member AvatarMember
		if err = rows.Scan(&groupID, &member.PersonID, &member.Name, &member.Avatar); err != nil {
			return nil, err
		}
		out[groupID] = append(out[groupID], member)
	}
	return out, rows.Err()
}
