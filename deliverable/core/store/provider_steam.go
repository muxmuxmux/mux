package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"most/core/knowledge"
)

const (
	SteamRosterCollection   = "steam.friends"
	SteamRequestsCollection = "steam.incoming_requests"
)

func isSteamAccount(account string) bool { return strings.HasPrefix(account, "steam/") }

func needsSteamCapture(ctx context.Context, tx *sql.Tx, account, collection string, changed bool) (bool, error) {
	if changed {
		return true, nil
	}
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM most_provider_stream
		WHERE account_id=? AND collection=? AND scope='')`, account, collection).Scan(&exists)
	return !exists, err
}

func recordSteamRoster(ctx context.Context, tx *sql.Tx, account string, entries []DirectoryEntry, ids []int64, changed bool) error {
	needed, err := needsSteamCapture(ctx, tx, account, SteamRosterCollection, changed)
	if err != nil || !needed {
		return err
	}
	type avatar struct{ hash, uri string }
	avatars := make(map[int64]avatar)
	rows, err := tx.QueryContext(ctx, `SELECT i.id,json_extract(i.extra,'$.steam_avatar_applied'),i.avatar
		FROM most_identity_source src JOIN most_identity i ON i.id=src.identity_id
		WHERE src.account_id=? AND src.origin='directory' AND src.relation='friend' AND i.network='steam'
		AND i.avatar<>'' AND i.avatar=json_extract(i.extra,'$.steam_avatar_ref')
		AND COALESCE(json_extract(i.extra,'$.steam_avatar_applied'),'')<>''`, account)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var applied avatar
		if err := rows.Scan(&id, &applied.hash, &applied.uri); err != nil {
			rows.Close()
			return err
		}
		avatars[id] = applied
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	batch := knowledge.Batch{AccountID: account, Collection: SteamRosterCollection, SchemaVersion: 1,
		Coverage: knowledge.Snapshot, RetainOmittedFields: true, Records: make([]knowledge.Record, 0, len(entries))}
	for index, entry := range entries {
		record := knowledge.Record{NativeKey: entry.NativeID, Kind: "identity", IdentityID: &ids[index]}
		addProviderFact(&record, "relationship.kind", "friend")
		addProviderFact(&record, "contact.name", entry.Name)
		hash := entry.Extra["steam_avatar_expected"]
		addProviderFact(&record, "steam.avatar_hash", hash)
		if applied, ok := avatars[ids[index]]; ok && applied.hash == hash {
			addProviderFact(&record, "contact.avatar_ref", applied.uri)
		}
		batch.Records = append(batch.Records, record)
	}
	return applyProviderBatch(ctx, tx, batch)
}

func recordSteamRequests(ctx context.Context, tx *sql.Tx, account string, requests []*StoredRequest, changed bool) error {
	needed, err := needsSteamCapture(ctx, tx, account, SteamRequestsCollection, changed)
	if err != nil || !needed {
		return err
	}
	batch := knowledge.Batch{AccountID: account, Collection: SteamRequestsCollection, SchemaVersion: 1,
		Coverage: knowledge.Snapshot, Records: make([]knowledge.Record, 0, len(requests))}
	seen := make(map[string]bool, len(requests))
	for _, request := range requests {
		if request.Kind != RequestFriend || seen[request.NativeID] {
			continue
		}
		seen[request.NativeID] = true
		record := knowledge.Record{NativeKey: request.NativeID, Kind: "request"}
		addProviderFact(&record, "contact.name", request.Name)
		addProviderFact(&record, "request.direction", "incoming")
		addProviderFact(&record, "request.state", "pending")
		addProviderFact(&record, "request.actionability", "open_in_app")
		addProviderFact(&record, "request.open_url", request.URL)
		batch.Records = append(batch.Records, record)
	}
	return applyProviderBatch(ctx, tx, batch)
}

func recordSteamAvatar(ctx context.Context, tx *sql.Tx, account string, identityID int64, hash, uri string) error {
	var peer string
	err := tx.QueryRowContext(ctx, `SELECT r.native_key FROM most_provider_stream p
		JOIN most_provider_record r ON r.stream_id=p.id WHERE p.account_id=? AND p.collection=? AND p.scope=''
		AND r.identity_id=?`, account, SteamRosterCollection, identityID).Scan(&peer)
	if errors.Is(err, sql.ErrNoRows) {
		// A captured complete roster will attach any matching verified cached avatar later.
		return nil
	}
	if err != nil {
		return err
	}
	record := knowledge.Record{NativeKey: peer, Kind: "identity", IdentityID: &identityID}
	addProviderFact(&record, "steam.avatar_hash", hash)
	if uri == "" {
		record.ClearFields = []string{"contact.avatar_ref"}
	} else {
		addProviderFact(&record, "contact.avatar_ref", uri)
	}
	return applyProviderBatch(ctx, tx, knowledge.Batch{AccountID: account, Collection: SteamRosterCollection,
		SchemaVersion: 1, Coverage: knowledge.Delta, Records: []knowledge.Record{record}})
}
