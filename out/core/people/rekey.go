package people

import (
	"context"
	"encoding/json"
)

// hasLIDMap reports whether the WhatsApp connector has made its LID map: not when it never ran.
func (e *Engine) hasLIDMap(ctx context.Context) (bool, error) {
	var n int
	err := e.s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'whatsmeow_lid_map'`).Scan(&n)
	return n != 0, err
}

// lidPhones reads the WhatsApp connector's LID map (people.md "Keys"), without writing it, as
// WhatsApp user ID ("lid-<n>") → the paired number as the connector keeps it, which lidPhone reads.
// It is empty when WhatsApp never ran.
func (e *Engine) lidPhones(ctx context.Context) (map[string]string, error) {
	if ok, err := e.hasLIDMap(ctx); err != nil || !ok {
		return map[string]string{}, err
	}
	rows, err := e.s.DB.QueryContext(ctx, `SELECT lid, pn FROM whatsmeow_lid_map`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var lid, pn string
		if err = rows.Scan(&lid, &pn); err != nil {
			return nil, err
		}
		out["lid-"+lid] = pn
	}
	return out, rows.Err()
}

// lidPhone is the E.164 phone of a number from the LID map, or "" when it is not a usable one. The
// map holds every account the connector has seen, so callers read only the entries they need.
func lidPhone(pn string) string {
	if pn == "" {
		return ""
	}
	return NormalizePhone("+"+pn, "")
}

// KeysFromLIDMap gives every WhatsApp LID identity the phone key its LID map entry pairs it with, so
// a LID and the phone JID of the same account auto-merge (chat-networks.md "WhatsApp LIDs"). It runs
// before every regrouping, because pairings arrive over time. It returns how many keys it added.
func (e *Engine) KeysFromLIDMap(ctx context.Context) (int, error) {
	db := e.s.DB
	if ok, err := e.hasLIDMap(ctx); err != nil || !ok {
		return 0, err
	}
	// The map holds every account the connector has seen, so only the entries of the identities
	// still without a phone are read.
	rows, err := db.QueryContext(ctx, `
		SELECT i.id, m.pn FROM most_identity i CROSS JOIN whatsmeow_lid_map m ON m.lid = substr(i.native_id, 5)
		WHERE i.network = 'whatsapp' AND i.native_id LIKE 'lid-%'
		AND NOT EXISTS (SELECT 1 FROM most_identity_key k WHERE k.identity_id = i.id AND k.type = 'phone')`)
	if err != nil {
		return 0, err
	}
	type add struct {
		id    int64
		phone string
	}
	var adds []add
	for rows.Next() {
		var id int64
		var pn string
		if err = rows.Scan(&id, &pn); err != nil {
			rows.Close()
			return 0, err
		}
		if phone := lidPhone(pn); phone != "" {
			adds = append(adds, add{id, phone})
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, err
	}
	for _, a := range adds {
		if err = e.s.AddIdentityKey(ctx, a.id, "phone", a.phone); err != nil {
			return 0, err
		}
	}
	return len(adds), nil
}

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
	lidPhones, err := e.lidPhones(ctx)
	if err != nil {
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
		if network == "whatsapp" {
			if phone := lidPhone(lidPhones[nativeID]); phone != "" {
				gk.want = append(gk.want, [2]string{"phone", phone})
			}
		}
		all = append(all, gk)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, err
	}
	// Every ghost-backed identity's keys in one read, not one query per identity.
	rows, err = db.QueryContext(ctx, `
		SELECT k.identity_id, k.type, k.value FROM most_identity_key k
		WHERE k.identity_id IN (SELECT i.id FROM most_identity i JOIN ghost g ON g.bridge_id = i.network AND g.id = i.native_id)`)
	if err != nil {
		return 0, err
	}
	haveKeys := map[int64][][2]string{}
	for rows.Next() {
		var id int64
		var k [2]string
		if err = rows.Scan(&id, &k[0], &k[1]); err != nil {
			rows.Close()
			return 0, err
		}
		haveKeys[id] = append(haveKeys[id], k)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, err
	}
	changed := 0
	for _, gk := range all {
		have := haveKeys[gk.identity]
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
