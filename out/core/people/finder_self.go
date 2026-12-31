package people

import (
	"context"
	"slices"

	"most/core/store"
)

func (e *Engine) appleFinderSelfRefs(ctx context.Context, snap *snapshot) (map[Ref]bool, error) {
	if !slices.ContainsFunc(snap.idents, func(identity identRow) bool {
		return identity.Ref.Network == store.AppleFindMyNetwork
	}) {
		return nil, nil
	}
	accounts, err := e.s.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	membership, err := e.s.LoadMembership(ctx)
	if err != nil {
		return nil, err
	}
	selfLogins := map[Ref]bool{}
	for _, identity := range snap.idents {
		if snap.selfRefs[identity.Ref] {
			selfLogins[identity.Ref] = true
		}
	}
	profilesByEmail := map[string]map[string]bool{}
	for _, account := range accounts {
		if account.Kind != "email" || account.State != "CONNECTED" || account.BridgeID != "" ||
			(account.Network != "gmail" && account.Network != "outlook") ||
			!selfLogins[Ref{Network: account.Network, NativeID: account.LoginID}] {
			continue
		}
		if email := NormalizeEmail(account.LoginID); email != "" {
			if profilesByEmail[email] == nil {
				profilesByEmail[email] = map[string]bool{}
			}
			for _, profile := range membership.AccountProfiles(account.ID) {
				profilesByEmail[email][profile] = true
			}
		}
	}
	if len(profilesByEmail) == 0 {
		return nil, nil
	}
	declined, err := e.appleFinderSelfOptOuts(ctx)
	if err != nil {
		return nil, err
	}
	linked := map[Ref]bool{}
	for _, account := range accounts {
		profiles := profilesByEmail[NormalizeEmail(account.RemoteName)]
		if !verifiedAppleFinderAccount(account) || len(profiles) == 0 ||
			slices.ContainsFunc(membership.AccountProfiles(account.ID), func(profile string) bool { return !profiles[profile] }) {
			continue
		}
		owned, err := e.appleFinderOwnedIDs(ctx, account.ID)
		if err != nil {
			return nil, err
		}
		if len(owned) == 0 {
			continue
		}
		devices, err := e.s.FinderDevices(ctx, account.ID, 0, 0)
		if err != nil {
			return nil, err
		}
		for _, device := range devices {
			ref := Ref{Network: store.AppleFindMyNetwork, NativeID: store.FinderDeviceNativeID(account.ID, device.DeviceID)}
			if device.Source == "provider" && device.Relationship == "owned" && !declined[ref.NativeID] && slices.Contains(owned, device.DeviceID) {
				linked[ref] = true
			}
		}
	}
	return linked, nil
}

func (e *Engine) appleFinderSelfOptOuts(ctx context.Context) (map[string]bool, error) {
	rows, err := e.s.DB.QueryContext(ctx, `SELECT native_id FROM most_self_identity WHERE network = ? AND state = ?`,
		store.AppleFindMyNetwork, SelfNotMine)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
