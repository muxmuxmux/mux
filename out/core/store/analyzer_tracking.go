package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	trk "most/core/tracking"
)

type AnalyzerTrackingEvidence struct {
	TrackingID, ConversationID, WitnessID int64
	Title, Anchor, Revision               string
	Card                                  trk.Details
	Automatic                             trk.Finding
	Previous                              *trk.ReviewedFieldVersion
	sources                               []InboxFollowupSource
	sourceTS                              int64
	cardJSON                              string
}

// AnalyzerTrackingEvidence is available only when ordinary Tracking authenticated
// this exact original and matched it to one canonical parcel or flight.
func (s *Store) AnalyzerTrackingEvidence(ctx context.Context, members *Membership, profile string, item *Item) (*AnalyzerTrackingEvidence, error) {
	prefs, err := s.Prefs(ctx, "tracking")
	if err != nil || prefs["enabled"] == "0" {
		return nil, err
	}
	rows, err := s.queryer().QueryContext(ctx, `SELECT t.id,t.conversation_id,p.id,t.card,src.finding,t.updated_ts,src.ts
		FROM most_tracking_source src JOIN most_tracking t ON t.id=src.tracking_id
		JOIN most_item p ON p.conversation_id=t.conversation_id AND p.account_id=? AND p.kind='tracking' AND p.event_type='most.tracking'
		WHERE src.item_native_id=? AND src.authenticated=1 AND t.kind IN (?,?) AND t.archived_ts=0
		AND CASE WHEN json_valid(p.payload) THEN json_extract(p.payload,'$.source_item_id') END=?
		AND CASE WHEN json_valid(p.payload) THEN json_extract(p.payload,'$.source_conversation_id') END=?
		AND CASE WHEN json_valid(p.payload) THEN json_extract(p.payload,'$.source_native_id') END=? LIMIT 2`,
		followupTrackingAccount, item.NativeID, trk.KindDelivery, trk.KindFlight, item.ID, item.ConversationID, item.NativeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var evidence AnalyzerTrackingEvidence
	var automatic string
	var updated int64
	if !rows.Next() {
		return nil, rows.Err()
	}
	if err := rows.Scan(&evidence.TrackingID, &evidence.ConversationID, &evidence.WitnessID, &evidence.cardJSON, &automatic, &updated, &evidence.sourceTS); err != nil {
		return nil, err
	}
	if rows.Next() {
		return nil, nil
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if json.Unmarshal([]byte(evidence.cardJSON), &evidence.Card) != nil || json.Unmarshal([]byte(automatic), &evidence.Automatic) != nil ||
		evidence.Card.Kind != evidence.Automatic.Kind {
		return nil, nil
	}
	keyType := "tn"
	if evidence.Card.Kind == trk.KindFlight {
		keyType = "flight"
	}
	var key string
	for _, candidate := range evidence.Automatic.Keys() {
		if candidate.Type != keyType {
			continue
		}
		if key != "" && key != candidate.Value {
			return nil, nil
		}
		key = candidate.Value
	}
	if key == "" {
		return nil, nil
	}
	var exact bool
	if err := s.queryer().QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_tracking_key
		WHERE tracking_id=? AND type=? AND value=?)`, evidence.TrackingID, keyType, key).Scan(&exact); err != nil || !exact {
		return nil, err
	}
	target, err := s.FollowupTrackingTarget(ctx, members, profile, evidence.WitnessID)
	if err != nil || target == nil || target.ConversationID != evidence.ConversationID {
		return nil, err
	}
	evidence.Anchor, evidence.Title, evidence.sources = target.Anchor, target.Title, target.Sources
	raw, _ := json.Marshal([]any{target.Anchor, item.ID, evidence.TrackingID, updated, evidence.cardJSON, automatic})
	digest := sha256.Sum256(raw)
	evidence.Revision = hex.EncodeToString(digest[:])
	return &evidence, nil
}

// FindAnalyzerTrackingCorrection returns original email witnesses in descending
// Tracking order, starting with the single source that asserted the current field.
func (s *Store) FindAnalyzerTrackingCorrection(ctx context.Context, evidence *AnalyzerTrackingEvidence, item *Item) ([]*Item, error) {
	if item.TS <= 0 || evidence.sourceTS != item.TS {
		return nil, nil
	}
	var terminal bool
	if err := s.queryer().QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_tracking_source
		WHERE tracking_id=? AND authenticated=1 AND CASE WHEN NOT json_valid(finding) THEN 1
		ELSE json_extract(finding,'$.status') IN (?,?,?,?) END)`,
		evidence.TrackingID, trk.StatusCancelled, trk.StageDelivered, trk.FlightDeparted, trk.FlightLanded).Scan(&terminal); err != nil || terminal {
		return nil, err
	}
	rows, err := s.queryer().QueryContext(ctx, `SELECT item_native_id,ts,method,finding FROM most_tracking_source
		WHERE tracking_id=? AND authenticated=1 AND CASE
			WHEN NOT json_valid(finding) THEN 1
			WHEN ?='flight' THEN coalesce(json_extract(finding,'$.from.gate'),'')<>''
			ELSE coalesce(json_extract(finding,'$.expected_ts'),0)>0 OR coalesce(json_extract(finding,'$.expected_date'),'')<>''
		END ORDER BY ts DESC,item_native_id DESC LIMIT ?`, evidence.TrackingID, evidence.Card.Kind, maxFollowupTrackingSources+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type sourceProof struct {
		nativeID, raw string
		ts            int64
	}
	var fieldSources []sourceProof
	var previous trk.ReviewedFieldVersion
	for rows.Next() {
		var src sourceProof
		var method string
		if err := rows.Scan(&src.nativeID, &src.ts, &method, &src.raw); err != nil {
			return nil, err
		}
		if src.ts >= item.TS || src.nativeID == item.NativeID || method != trk.MethodRules && method != trk.MethodMarkup ||
			len(fieldSources) == maxFollowupTrackingSources {
			return nil, nil
		}
		var finding trk.Finding
		if json.Unmarshal([]byte(src.raw), &finding) != nil || finding.Kind != evidence.Card.Kind || !trk.HasReviewedField(finding.Details) {
			return nil, nil
		}
		if len(fieldSources) == 0 {
			version, ok := trk.ReviewFieldVersion(finding.Details, src.nativeID, src.ts)
			current, currentOK := trk.ReviewFieldVersion(evidence.Card, src.nativeID, src.ts)
			if !ok || !currentOK || current != version {
				return nil, nil
			}
			previous = version
		} else if previous.SourceTS == src.ts {
			return nil, nil
		}
		fieldSources = append(fieldSources, src)
	}
	if err := rows.Err(); err != nil || len(fieldSources) == 0 {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	scoped := make(map[string]InboxFollowupSource, len(evidence.sources))
	for _, source := range evidence.sources {
		scoped[source.ItemNativeID] = source
	}
	originals := make([]*Item, 0, len(fieldSources))
	proof := []any{evidence.Revision, previous}
	for _, field := range fieldSources {
		source, ok := scoped[field.nativeID]
		if !ok || source.AccountID != item.AccountID {
			return nil, nil
		}
		original, err := s.AnalyzerUnredactedItem(ctx, source.ItemID)
		if err != nil || original == nil || original.Kind != "email" || original.TS != field.ts ||
			original.AccountID != source.AccountID || original.ConversationID != source.ConversationID ||
			original.NativeID != source.ItemNativeID {
			return nil, err
		}
		originals = append(originals, original)
		fingerprint := AnalyzerItemFingerprint(original.AccountID, original.NativeID, original.Kind, original.Summary, string(original.Payload))
		proof = append(proof, []string{fingerprint, field.raw})
	}
	serialized, _ := json.Marshal(proof)
	digest := sha256.Sum256(serialized)
	evidence.Previous, evidence.Revision = &previous, hex.EncodeToString(digest[:])
	return originals, nil
}

// ApplyAnalyzerTrackingFact runs inside the same transaction that consumes the
// review. The approved supplement does not schedule polls or emit notifications.
func (s *Store) ApplyAnalyzerTrackingFact(ctx context.Context, evidence AnalyzerTrackingEvidence, item *Item, fact trk.MissingFact, location *time.Location, now int64) error {
	if s.readTx == nil {
		return errors.New("Tracking update requires the review transaction")
	}
	finding, valid := fact.Finding(evidence.Card.Kind, location)
	card := evidence.Card
	if !valid {
		return ErrAnalyzerReviewChanged
	}
	if evidence.Previous == nil {
		valid = trk.FillReviewedFact(&card, finding)
	} else {
		finding.ReviewAfter = evidence.Previous
		valid = trk.ApplyReviewedCorrection(&card, finding, *evidence.Previous, item.TS)
	}
	if !valid {
		return ErrAnalyzerReviewChanged
	}
	identity, _ := json.Marshal([]any{evidence.Anchor, item.ID, fact.Field})
	digest := sha256.Sum256(identity)
	native := "tracking-review/" + hex.EncodeToString(digest[:])
	rawFinding, err := json.Marshal(finding)
	if err != nil {
		return err
	}
	res, err := s.readTx.ExecContext(ctx, `INSERT INTO most_tracking_source(tracking_id,item_native_id,ts,authenticated,method,finding)
		VALUES(?,?,?,1,?,?) ON CONFLICT DO NOTHING`, evidence.TrackingID, native, item.TS, trk.MethodReviewed, string(rawFinding))
	if err != nil {
		return err
	}
	if changed, err := res.RowsAffected(); err != nil || changed != 1 {
		return ErrAnalyzerReviewChanged
	}
	rawCard, err := json.Marshal(card)
	if err != nil {
		return err
	}
	start, end := trk.Window(&card)
	res, err = s.readTx.ExecContext(ctx, `UPDATE most_tracking SET card=?,start_ts=?,end_ts=?,updated_ts=?
		WHERE id=? AND conversation_id=? AND card=?`, string(rawCard), start, end, now, evidence.TrackingID, evidence.ConversationID, evidence.cardJSON)
	if err != nil {
		return err
	}
	if changed, err := res.RowsAffected(); err != nil || changed != 1 {
		return ErrAnalyzerReviewChanged
	}
	payload, _ := json.Marshal(map[string]any{"source": trk.MethodReviewed, "source_item_id": item.ID,
		"source_conversation_id": item.ConversationID, "source_native_id": item.NativeID, "authenticated": true,
		"method": trk.MethodReviewed})
	_, err = s.readTx.ExecContext(ctx, `INSERT INTO most_item (account_id,conversation_id,kind,native_id,event_type,ts,summary,payload)
		VALUES(?,?,'tracking',?,'most.tracking',?,?,?)`, followupTrackingAccount, evidence.ConversationID, native, now, finding.Line, string(payload))
	return err
}
