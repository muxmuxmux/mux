package store

import "context"

// VoiceNote is one voice note a person sent, for their Voice clone page (talk-mode.md "The Voice
// clone page"): the item, its network and the title of the chat it is in.
type VoiceNote struct {
	Item      *Item  `json:"item"`
	Network   string `json:"network"`
	ChatTitle string `json:"chat_title"`
	ChatKind  string `json:"chat_kind"`
}

// PersonVoiceNotes lists, newest first, the voice notes the person sent in any chat, 1:1 or group:
// messages marked as voice (MSC3245) whose sender identity belongs to the person, never the
// user's own, and only those whose audio is stored on the device.
func (s *Store) PersonVoiceNotes(ctx context.Context, personID int64, limit int) ([]*VoiceNote, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.queryer().QueryContext(ctx, `SELECT `+itemCols+`, COALESCE(a.network, ''), COALESCE(c.title, ''), COALESCE(c.kind, '')`+itemFrom+`
		LEFT JOIN most_account a ON a.id = it.account_id
		LEFT JOIN most_conversation c ON c.id = it.conversation_id
		WHERE it.kind = 'message' AND it.from_me = 0 AND it.relation_type = '' AND it.blob_ref <> ''
			AND json_valid(it.payload)
			AND json_extract(it.payload, '$.msgtype') = 'm.audio'
			AND json_type(it.payload, '$."org.matrix.msc3245.voice"') IS NOT NULL
			AND it.sender_identity_id IN (SELECT identity_id FROM most_person_identity WHERE person_id = ?)
		ORDER BY it.ts DESC, it.id DESC LIMIT ?`, personID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	// An empty list, never null: the app decodes a JSON array.
	out := []*VoiceNote{}
	for rows.Next() {
		v := &VoiceNote{}
		it, err := scanItem(rowExtra{rows, []any{&v.Network, &v.ChatTitle, &v.ChatKind}})
		if err != nil {
			return nil, err
		}
		v.Item = it
		out = append(out, v)
	}
	return out, rows.Err()
}

// rowExtra scans an item row followed by extra columns.
type rowExtra struct {
	row   interface{ Scan(...any) error }
	extra []any
}

func (r rowExtra) Scan(dest ...any) error {
	return r.row.Scan(append(dest, r.extra...)...)
}
