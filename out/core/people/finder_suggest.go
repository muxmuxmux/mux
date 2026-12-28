package people

import (
	"context"
	"encoding/json"
	"strings"

	"most/core/store"
)

func (e *Engine) appleFinderContactPairs(ctx context.Context, snap *snapshot, plans []*personPlan, excluded map[int64]bool) ([][2]int, error) {
	devicesByIdentity := map[int64]int{}
	for index, plan := range plans {
		if plan.self || excluded[plan.id] || len(plan.members) != 1 {
			continue
		}
		identity := snap.idents[plan.members[0]]
		if identity.Ref.Network == store.AppleFindMyNetwork {
			devicesByIdentity[identity.ID] = index
		}
	}
	if len(devicesByIdentity) == 0 {
		return nil, nil
	}

	accounts, err := e.s.ListAccountsByNetwork(ctx, store.AppleFindMyNetwork)
	if err != nil {
		return nil, err
	}
	personByIdentity := map[int64]int{}
	for index, plan := range plans {
		for _, member := range plan.members {
			personByIdentity[snap.idents[member].ID] = index
		}
	}
	var pairs [][2]int
	for _, account := range accounts {
		if !verifiedAppleFinderAccount(account) {
			continue
		}
		email := NormalizeEmail(account.RemoteName)
		if email == "" {
			continue
		}
		owned, err := e.appleFinderOwnedIDs(ctx, account.ID)
		if err != nil {
			return nil, err
		}
		if len(owned) == 0 {
			continue
		}
		owner, err := e.appleFinderContactByEmail(ctx, email, snap, plans, personByIdentity)
		if err != nil {
			return nil, err
		}
		if owner < 0 || excluded[plans[owner].id] || snap.onlyInMarketplace(plans[owner].members) {
			continue
		}
		devices, err := e.s.FinderDevices(ctx, account.ID, 0, 0)
		if err != nil {
			return nil, err
		}
		ownedIDs := make(map[string]bool, len(owned))
		for _, id := range owned {
			ownedIDs[id] = true
		}
		nameCounts := map[string]int{}
		for _, device := range devices {
			nameCounts[strings.ToLower(strings.TrimSpace(device.Name))]++
		}
		for _, device := range devices {
			index, candidate := devicesByIdentity[device.IdentityID]
			if !candidate || index == owner || device.Source != "provider" || device.Relationship != "owned" || !ownedIDs[device.DeviceID] ||
				nameCounts[strings.ToLower(strings.TrimSpace(device.Name))] != 1 {
				continue
			}
			pairs = append(pairs, [2]int{min(owner, index), max(owner, index)})
		}
	}
	return pairs, nil
}

// Use the exact stored address rather than the fuzzy Gmail alias form used for contact grouping.
func (e *Engine) appleFinderContactByEmail(ctx context.Context, email string, snap *snapshot, plans []*personPlan, personByIdentity map[int64]int) (int, error) {
	for ref := range snap.selfRefs {
		switch ref.Network {
		case "gmail", "imap", "pop3", "outlook":
			if NormalizeEmail(ref.NativeID) == email {
				return -1, nil
			}
		}
	}
	rows, err := e.s.DB.QueryContext(ctx, `SELECT identity_id FROM most_identity_key WHERE type = 'email' AND value = ?`, email)
	if err != nil {
		return -1, err
	}
	defer rows.Close()
	owner := -1
	for rows.Next() {
		var identityID int64
		if err := rows.Scan(&identityID); err != nil {
			return -1, err
		}
		person, found := personByIdentity[identityID]
		if !found {
			continue
		}
		if plans[person].self {
			return -1, nil
		}
		if !IsContactNetwork(snap.idents[snap.byID[identityID]].Ref.Network) {
			continue
		}
		if owner >= 0 && owner != person {
			return -1, nil
		}
		owner = person
	}
	return owner, rows.Err()
}

func verifiedAppleFinderAccount(a *store.Account) bool {
	return a.Network == store.AppleFindMyNetwork && a.Kind == store.FinderAccountKind && a.State == "CONNECTED" &&
		a.BridgeID == "" && a.LoginID == a.ID && strings.HasPrefix(a.ID, store.AppleFindMyNetwork+":provider:")
}

func (e *Engine) appleFinderOwnedIDs(ctx context.Context, accountID string) ([]string, error) {
	ownership, err := e.s.SourceState(ctx, accountID, store.AppleFinderOwnedDevicesState)
	if err != nil || ownership == "" {
		return nil, err
	}
	var owned []string
	if json.Unmarshal([]byte(ownership), &owned) != nil {
		return nil, nil
	}
	return owned, nil
}
