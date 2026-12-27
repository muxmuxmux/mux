package api

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"

	"most/core/appserver"
	"most/core/store"
	tb "most/core/toolbroker"
)

// OpenAppServerInbox opens a standalone test snapshot without starting Core or any providers.
// The snapshot must remain immutable for the lifetime of the bound listener.
func OpenAppServerInbox(ctx context.Context, dataDir, profileID, accountID string) (appserver.ReadInbox, func(), error) {
	if dataDir == "" {
		return nil, nil, errors.New("app server requires an explicit snapshot directory")
	}
	path, err := filepath.Abs(filepath.Join(dataDir, "most.db"))
	if err != nil {
		return nil, nil, err
	}
	db, err := openAppServerSnapshot(ctx, path)
	if err != nil {
		return nil, nil, err
	}
	closeDB := func() { _ = db.Close() }
	read, err := bindAppServerInbox(ctx, store.New(db), profileID, accountID)
	if err != nil {
		closeDB()
		return nil, nil, err
	}
	return read, closeDB, nil
}

func openAppServerSnapshot(ctx context.Context, path string) (*sql.DB, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("app server requires an existing standalone most.db snapshot")
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err = os.Lstat(path + suffix); !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("app server snapshot must have no SQLite journal sidecars")
		}
	}
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1&_query_only=true"}).String()
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(3)
	db.SetMaxIdleConns(3)
	var version int
	if err := db.QueryRowContext(ctx, `SELECT version FROM most_version`).Scan(&version); err != nil || version != store.CurrentSchemaVersion() {
		_ = db.Close()
		return nil, errors.New("app server snapshot must use the current Store schema")
	}
	return db, nil
}

// bindAppServerInbox binds the private host's device credential to an exact profile and chat
// account. Neither scope comes from wire input. Account, profile, and projection share a read
// snapshot so every answer uses one consistent view.
func bindAppServerInbox(ctx context.Context, reads *store.Store, profileID, accountID string) (appserver.ReadInbox, error) {
	if profileID == "" || profileID == store.EverythingProfile || accountID == "" {
		return nil, appserver.ErrScopeUnavailable
	}
	initial, release, err := reads.ReadSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	profile, err := initial.GetProfile(ctx, profileID)
	if err != nil || profile == nil {
		return nil, errors.Join(appserver.ErrScopeUnavailable, err)
	}
	account, err := initial.GetAccount(ctx, accountID)
	if err != nil || account == nil || account.Kind != "chat" || account.Network == "" ||
		slices.Contains(mcpExcludedNetworks, account.Network) || account.Network == store.CalendarFeedNetwork {
		return nil, errors.Join(appserver.ErrScopeUnavailable, err)
	}
	return func(ctx context.Context, limit int) ([]appserver.Conversation, error) {
		if limit < 1 || limit > appserver.MaxInboxLimit {
			return nil, errors.New("inbox limit is outside the supported bound")
		}
		snapshot, release, err := reads.ReadSnapshot(ctx)
		if err != nil {
			return nil, err
		}
		defer release()
		current, err := snapshot.GetAccount(ctx, accountID)
		if err != nil {
			return nil, err
		}
		if current == nil || current.CreatedTS != account.CreatedTS || current.Kind != account.Kind ||
			current.Network != account.Network || current.LoginID != account.LoginID || current.BridgeID != account.BridgeID {
			return nil, appserver.ErrScopeUnavailable
		}
		members, err := snapshot.LoadMembership(ctx)
		if err != nil {
			return nil, err
		}
		currentProfile := members.Profile(profileID)
		if currentProfile == nil || currentProfile.CreatedTS != profile.CreatedTS {
			return nil, appserver.ErrScopeUnavailable
		}
		return previewAppInbox(ctx, snapshot, members, profileID, accountID, limit)
	}, nil
}

func previewAppInbox(ctx context.Context, reads *store.Store, members *store.Membership, profileID, accountID string, limit int) ([]appserver.Conversation, error) {
	// Page past conversations outside the profile without projecting them into the response.
	const batch, maxBatches = 100, 20
	page := store.ConversationPage{AccountID: accountID, Limit: batch}
	out := make([]appserver.Conversation, 0, limit)
	for range maxBatches {
		rows, err := reads.ConversationsKeyset(ctx, page)
		if err != nil {
			return nil, err
		}
		for _, chat := range rows {
			page.BeforeTS, page.BeforeID = chat.LastActivityTS, chat.ID
			if chatDomain(chat) != tb.ScopeChats || !members.In(chat, profileID) {
				continue
			}
			title, _ := clip(chat.Title, 512)
			out = append(out, appserver.Conversation{ID: chat.ID, Kind: chat.Kind, Title: title,
				LastActivityTS: chat.LastActivityTS, UnreadCount: chat.UnreadCount})
			if len(out) == limit {
				return out, nil
			}
		}
		if len(rows) < batch {
			break
		}
	}
	return out, nil
}
