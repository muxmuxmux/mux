package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"most/core/devicesync"
	"most/core/localmx"
	"most/core/store"

	"maunium.net/go/mautrix/bridgev2"
)

const deviceAccountHistoryPage = 64

type deviceAccountPrincipal struct {
	network, login, realm string
}

// The proof identifies an already-known account within one verified pairing. It grants no
// processing authority; the peer transport authenticates the caller and the store scopes writes.
func (principal deviceAccountPrincipal) proof(device, peer string) string {
	if device > peer {
		device, peer = peer, device
	}
	data, _ := json.Marshal([]string{"mux-paired-account-history-v1", device, peer, principal.network, principal.login, principal.realm})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func pairedHistoryAccountPrincipal(account *store.Account, login *bridgev2.UserLogin) (deviceAccountPrincipal, bool) {
	if account == nil || account.Network != "matrix" || account.Kind != "chat" || account.BridgeID != "matrix" ||
		account.LoginID == "" || account.ID != "matrix:"+account.LoginID || account.LoggedOutLocally() ||
		login == nil || login.UserLogin == nil || login.UserMXID != localmx.OwnerMXID ||
		string(login.ID) != account.LoginID || string(login.BridgeID) != account.BridgeID {
		return deviceAccountPrincipal{}, false
	}
	connector, ok := login.Client.(interface{ PairedHistoryPrincipal() (string, string) })
	if !ok {
		return deviceAccountPrincipal{}, false
	}
	principal, realm := connector.PairedHistoryPrincipal()
	if principal != account.LoginID || realm == "" {
		return deviceAccountPrincipal{}, false
	}
	return deviceAccountPrincipal{account.Network, principal, realm}, true
}

func (c *Core) deviceAccountPrincipal(account *store.Account) (deviceAccountPrincipal, bool) {
	if account == nil || account.Network != "matrix" || account.LoggedOutLocally() {
		return deviceAccountPrincipal{}, false
	}
	login, err := c.cachedBridgeLogin(account)
	if err != nil {
		return deviceAccountPrincipal{}, false
	}
	return pairedHistoryAccountPrincipal(account, login)
}

func (c *Core) serveDeviceAccountHistory(ctx context.Context, device, peer string, query devicesync.AccountHistoryQuery) (devicesync.Batch[store.DeviceSyncChange], error) {
	var empty devicesync.Batch[store.DeviceSyncChange]
	accounts, err := c.reads.ListAccounts(ctx)
	if err != nil {
		return empty, err
	}
	var matched *store.Account
	for _, account := range accounts {
		if principal, ok := c.deviceAccountPrincipal(account); ok && principal.proof(device, peer) == query.Scope {
			if matched != nil {
				return empty, devicesync.ErrUnavailable
			}
			matched = account
		}
	}
	if matched == nil {
		return empty, devicesync.ErrUnavailable
	}
	page, err := c.Store.DeviceSyncExportAccount(ctx, matched, store.DeviceSyncAccountCursor{
		Generation: query.Generation, After: query.After, PeerAfter: query.PeerAfter,
	}, deviceAccountHistoryPage)
	if err != nil {
		return empty, err
	}
	current, err := c.Store.GetAccount(ctx, matched.ID)
	if err != nil {
		return empty, err
	}
	if principal, ok := c.deviceAccountPrincipal(current); !ok || principal.proof(device, peer) != query.Scope {
		return empty, devicesync.ErrUnavailable
	}
	return devicesync.Batch[store.DeviceSyncChange](page), nil
}

type deviceAccountHistoryStatus struct {
	Status  string `json:"status"`
	Cursor  int64  `json:"cursor"`
	Applied int    `json:"applied"`
}

func (c *Core) reconcileDeviceAccountHistory(raw json.RawMessage) (any, error) {
	var input struct {
		PeerID    string `json:"peer_id"`
		AccountID string `json:"account_id"`
	}
	if json.Unmarshal(raw, &input) != nil || input.PeerID == "" || input.AccountID == "" {
		return nil, devicesync.ErrInvalidResponse
	}
	var localDevice string
	var status deviceAccountHistoryStatus
	page, err := c.deviceSync.PullAccountHistory(c.ctx, input.PeerID,
		func(ctx context.Context, device, peer string) (devicesync.AccountHistoryQuery, error) {
			localDevice = device
			account, err := c.Store.GetAccount(ctx, input.AccountID)
			if err != nil {
				return devicesync.AccountHistoryQuery{}, err
			}
			principal, ok := c.deviceAccountPrincipal(account)
			if !ok {
				return devicesync.AccountHistoryQuery{}, devicesync.ErrUnavailable
			}
			scope := principal.proof(device, peer)
			cursor, err := c.Store.DeviceSyncAccountPosition(ctx, peer, account, scope)
			return devicesync.AccountHistoryQuery{Scope: scope, Generation: cursor.Generation, After: cursor.After, PeerAfter: cursor.PeerAfter}, err
		},
		func(ctx context.Context, query devicesync.AccountHistoryQuery, page devicesync.Batch[store.DeviceSyncChange]) error {
			account, err := c.Store.GetAccount(ctx, input.AccountID)
			if err != nil {
				return err
			}
			principal, ok := c.deviceAccountPrincipal(account)
			if !ok || principal.proof(localDevice, input.PeerID) != query.Scope {
				return devicesync.ErrUnavailable
			}
			status.Applied, err = c.Store.DeviceSyncApplyAccount(ctx, input.PeerID, account, query.Scope, store.DeviceSyncBatch(page))
			return err
		})
	if err != nil {
		return nil, err
	}
	status.Status, status.Cursor = page.Progress, page.Cursor
	return status, nil
}
