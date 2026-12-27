package store

import (
	"context"
	"database/sql"
)

func (s *Store) SaveMuxAIConversationInstruction(ctx context.Context, profile, scope, key, value string, validate func(*Store) error) error {
	return s.withActiveMatterProfile(ctx, profile, func(reader *Store, tx *sql.Tx) error {
		if err := validate(reader); err != nil {
			return err
		}
		return setPref(ctx, tx, scope, key, value)
	})
}
