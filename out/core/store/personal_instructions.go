package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	personalInstructionsKey       = "muxai.personal_instructions:"
	personalInstructionLimit      = 16
	personalInstructionTextLimit  = 512
	personalInstructionMatchLimit = 120
	personalInstructionWireLimit  = 2048
)

var (
	ErrPersonalInstructionMissing = errors.New("the personal instruction is unavailable")
	ErrPersonalInstructionStale   = errors.New("the personal instruction changed. Reopen it before saving")
	ErrPersonalInstructionProfile = errors.New("the active profile changed")
	ErrPersonalInstructionInvalid = errors.New("invalid personal instruction")
)

type PersonalInstruction struct {
	ID       int64  `json:"id"`
	Revision int64  `json:"revision"`
	Text     string `json:"text"`
	Enabled  bool   `json:"enabled"`
	Source   string `json:"source,omitempty"`
	Contains string `json:"contains,omitempty"`
}

type PersonalInstructionEdit struct {
	ID       int64   `json:"id"`
	Revision int64   `json:"expected_revision"`
	Text     *string `json:"text,omitempty"`
	Enabled  *bool   `json:"enabled,omitempty"`
	Source   *string `json:"source,omitempty"`
	Contains *string `json:"contains,omitempty"`
}

type personalInstructionSet struct {
	Version   int                                      `json:"version"`
	NextID    int64                                    `json:"next_id"`
	Entries   []PersonalInstruction                    `json:"entries"`
	Freshness map[int64]PersonalInstructionObservation `json:"freshness,omitempty"`
}

func decodePersonalInstructions(raw string) (personalInstructionSet, error) {
	doc := personalInstructionSet{Version: 1, NextID: 1, Entries: []PersonalInstruction{}}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			return doc, err
		}
	}
	if doc.Version != 1 || doc.NextID < 1 || len(doc.Entries) > personalInstructionLimit {
		return doc, errors.New("unsupported personal instruction data")
	}
	if doc.Entries == nil {
		doc.Entries = []PersonalInstruction{}
	}
	return doc, nil
}

func (s *Store) PersonalInstructions(ctx context.Context, profile string) ([]PersonalInstruction, error) {
	entries, _, err := s.PersonalInstructionsWithFreshness(ctx, profile)
	return entries, err
}

func (s *Store) PersonalInstructionsWithFreshness(ctx context.Context, profile string) ([]PersonalInstruction, map[int64]PersonalInstructionObservation, error) {
	raw, err := s.Meta(ctx, personalInstructionsKey+profile)
	if err != nil {
		return nil, nil, err
	}
	doc, err := decodePersonalInstructions(raw)
	return doc.Entries, doc.Freshness, err
}

// previewPersonalInstruction derives the same exact entry for a UI write or broker review.
func previewPersonalInstruction(entries []PersonalInstruction, edit PersonalInstructionEdit, remove bool) (PersonalInstruction, error) {
	var row PersonalInstruction
	if edit.ID != 0 {
		index := slices.IndexFunc(entries, func(row PersonalInstruction) bool { return row.ID == edit.ID })
		if index < 0 {
			return row, ErrPersonalInstructionMissing
		}
		row = entries[index]
		if edit.Revision != row.Revision {
			return row, ErrPersonalInstructionStale
		}
		if remove {
			return row, nil
		}
	} else if remove || edit.Revision != 0 || edit.Text == nil {
		return row, ErrPersonalInstructionMissing
	} else {
		row.Enabled = true
	}
	if edit.Text != nil {
		row.Text = strings.TrimSpace(*edit.Text)
	}
	if edit.Enabled != nil {
		row.Enabled = *edit.Enabled
	}
	if edit.Source != nil {
		row.Source = *edit.Source
	}
	if edit.Contains != nil {
		row.Contains = strings.TrimSpace(*edit.Contains)
	}
	if row.Text == "" || len(row.Text) > personalInstructionTextLimit || len(row.Contains) > personalInstructionMatchLimit ||
		!utf8.ValidString(row.Text) || !utf8.ValidString(row.Contains) {
		return row, fmt.Errorf("%w: enter an instruction of up to 512 bytes and a match phrase of up to 120 bytes", ErrPersonalInstructionInvalid)
	}
	switch row.Source {
	case "", "chat", "message", "email", "calendar":
	default:
		return row, fmt.Errorf("%w: choose a supported instruction source", ErrPersonalInstructionInvalid)
	}
	return row, nil
}

func (s *Store) PreviewPersonalInstruction(ctx context.Context, profile string, edit PersonalInstructionEdit, remove bool) (PersonalInstruction, error) {
	entries, err := s.PersonalInstructions(ctx, profile)
	if err != nil {
		return PersonalInstruction{}, err
	}
	return previewPersonalInstruction(entries, edit, remove)
}

// EditPersonalInstruction commits one profile-local edit with the live profile and revision check.
func (s *Store) EditPersonalInstruction(ctx context.Context, profile string, edit PersonalInstructionEdit, remove bool) (PersonalInstruction, error) {
	var row PersonalInstruction
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return row, err
	}
	defer tx.Rollback()
	doc, err := editablePersonalInstructions(ctx, tx, profile)
	if err != nil {
		return row, err
	}
	row, err = previewPersonalInstruction(doc.Entries, edit, remove)
	if err != nil {
		return row, err
	}
	index := slices.IndexFunc(doc.Entries, func(entry PersonalInstruction) bool { return entry.ID == edit.ID })
	switch {
	case remove:
		doc.Entries = slices.Delete(doc.Entries, index, index+1)
	case index < 0:
		if len(doc.Entries) == personalInstructionLimit {
			return row, fmt.Errorf("%w: this profile can save at most 16 personal instructions", ErrPersonalInstructionInvalid)
		}
		row.ID, row.Revision = doc.NextID, 1
		doc.NextID++
		doc.Entries = append(doc.Entries, row)
	case row == doc.Entries[index]:
		return row, nil
	default:
		row.Revision++
		doc.Entries[index] = row
	}
	delete(doc.Freshness, row.ID)
	enabled := make([]string, 0, len(doc.Entries))
	for _, entry := range doc.Entries {
		if entry.Enabled {
			enabled = append(enabled, entry.Text)
		}
	}
	wire, err := json.Marshal(enabled)
	if err != nil {
		return row, err
	}
	if len(wire) > personalInstructionWireLimit {
		return row, fmt.Errorf("%w: shorten or disable another enabled instruction", ErrPersonalInstructionInvalid)
	}
	if err := writePersonalInstructions(ctx, tx, profile, doc); err != nil {
		return row, err
	}
	return row, tx.Commit()
}

func editablePersonalInstructions(ctx context.Context, tx *sql.Tx, profile string) (personalInstructionSet, error) {
	var active string
	var profileExists bool
	err := tx.QueryRowContext(ctx, `SELECT `+followupProfileSQL+`,
		EXISTS (SELECT 1 FROM most_profile WHERE id=?)`, profile).Scan(&active, &profileExists)
	if err != nil {
		return personalInstructionSet{}, err
	}
	if profile != active || (!profileExists && profile != GlobalProfile && profile != EverythingProfile) {
		return personalInstructionSet{}, ErrPersonalInstructionProfile
	}
	var raw string
	if err := tx.QueryRowContext(ctx, `SELECT value FROM most_meta WHERE key=?`, personalInstructionsKey+profile).Scan(&raw); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return personalInstructionSet{}, err
	}
	return decodePersonalInstructions(raw)
}

func writePersonalInstructions(ctx context.Context, tx *sql.Tx, profile string, doc personalInstructionSet) error {
	body, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return setMeta(ctx, tx, personalInstructionsKey+profile, string(body))
}
