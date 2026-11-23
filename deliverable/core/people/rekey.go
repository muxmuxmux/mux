package people

import (
	"context"
	"encoding/json"
)

// RekeyFromGhosts re-derives the phone and email keys of every chat identity from what the bridges
// know about its ghost: the user ID itself (WhatsApp phone JIDs) and the contact identifiers
// (tel:, mailto:) bridgev2 keeps in its ghost table. It repairs keys written by older normalizers
// and picks up a changed default region. bridgev2's table is only read, never written.
// It returns how many identities changed.
func (e *Engine) RekeyFromGhosts(ctx context.Context) (int, error) {
	db := e.s.DB
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'ghost'`).Scan(&n); err != nil || n == 0 {
		return 0, err
	}
	rows, err := db.QueryContext(ctx, `
		SELECT i.id, i.network, i.native_id, g.identifiers, g.contact_info_set
		FROM most_identity i JOIN ghost g ON g.bridge_id = i.network AND g.id = i.native_id`)
	if err != nil {
		return 0, err
	}
	type ghostKeys struct {
		identity int64
		want     [][2]string
		complete bool
	}
	var all []ghostKeys
	for rows.Next() {
		var gk ghostKeys
		var network, nativeID, raw string
		if err = rows.Scan(&gk.identity, &network, &nativeID, &raw, &gk.complete); err != nil {
			rows.Close()
			return 0, err
		}
		var identifiers []string
		_ = json.Unmarshal([]byte(raw), &identifiers)
		gk.want = append(KeysFromNativeID(network, nativeID), KeysFromIdentifiers(identifiers)...)
		all = append(all, gk)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, err
	}
	changed := 0
	for _, gk := range all {
		have, err := e.s.IdentityKeys(ctx, gk.identity)
		if err != nil {
			return changed, err
		}
		want := map[[2]string]bool{}
		for _, k := range gk.want {
			want[k] = true
		}
		haveSet := map[[2]string]bool{}
		dirty := false
		for _, k := range have {
			haveSet[k] = true
			// Only drop a key when the bridge has reported the ghost's contact info.
			if !want[k] && gk.complete && (k[0] == "phone" || k[0] == "email") {
				if err = e.s.RemoveIdentityKey(ctx, gk.identity, k[0], k[1]); err != nil {
					return changed, err
				}
				dirty = true
			}
		}
		for k := range want {
			if !haveSet[k] {
				if err = e.s.AddIdentityKey(ctx, gk.identity, k[0], k[1]); err != nil {
					return changed, err
				}
				dirty = true
			}
		}
		if dirty {
			changed++
		}
	}
	return changed, nil
}
