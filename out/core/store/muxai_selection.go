package store

import "context"

// SaveMuxAIProviderSelection updates the model settings and selected route in one snapshot.
func (s *Store) SaveMuxAIProviderSelection(ctx context.Context, providers, selection string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := setMeta(ctx, tx, "muxai.providers", providers); err != nil {
		return err
	}
	if err := setMeta(ctx, tx, "muxai.selected", selection); err != nil {
		return err
	}
	return tx.Commit()
}
