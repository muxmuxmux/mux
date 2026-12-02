package people

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"most/core/store"
)

// GitHub profile suggestions (people.md "Suggestions", github.md "Matching"): a GitHub profile's
// Twitter username or social account that equals another identity's handle on that network is
// suggested, never linked automatically: the URL is text the person typed.

// loadSocial reads each identity's handle and canonical key, and the canonical keys its text
// names: a GitHub profile's social accounts, and a contact card's websites and IM addresses
// (people.md "Identifier matching").
func loadSocial(ctx context.Context, db *sql.DB, snap *snapshot) error {
	rows, err := db.QueryContext(ctx, `SELECT id, network, native_id, COALESCE(json_extract(extra, '$.handle'), ''),
			COALESCE(json_extract(extra, '$.github'), ''), COALESCE(json_extract(extra, '$.export_url'), ''),
			COALESCE(json_extract(extra, '$.contact_details'), '')
		FROM most_identity WHERE json_valid(extra) AND (json_extract(extra, '$.handle') IS NOT NULL
			OR network IN ('github', 'matrix', 'xmpp') OR json_extract(extra, '$.export_url') IS NOT NULL
			OR json_extract(extra, '$.contact_details') IS NOT NULL)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var network, nativeID, handle, gh, exportURL, details string
		if err = rows.Scan(&id, &network, &nativeID, &handle, &gh, &exportURL, &details); err != nil {
			return err
		}
		i, ok := snap.byID[id]
		if !ok {
			continue
		}
		r := &snap.idents[i]
		h := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(handle), "@"))
		if h != "" {
			if _, rest, found := strings.Cut(h, ":"); found && rest != "" {
				h = rest // "instagram:alice" is the handle "alice"
			}
			r.handle = network + ":" + h
		}
		switch {
		case network == store.InstagramExportNetwork && h != "":
			r.key = liveKey("instagram", "", h)
		case store.IsLinkedInArchiveIdentity(network, nativeID):
			r.key = CanonicalKey(exportURL)
		default:
			r.key = liveKey(network, nativeID, handle)
		}
		if network == "github" && gh != "" {
			var p struct {
				Twitter string `json:"twitter"`
				Social  []struct {
					URL string `json:"url"`
				} `json:"social"`
			}
			if json.Unmarshal([]byte(gh), &p) == nil {
				if t := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p.Twitter), "@")); t != "" {
					r.social = append(r.social, socialRef{"x:" + t, "github"})
				}
				for _, s := range p.Social {
					if k := CanonicalKey(s.URL); k != "" {
						r.social = append(r.social, socialRef{k, "github"})
					}
				}
			}
		}
		if IsContactNetwork(network) && details != "" {
			var values []store.ContactDetailValue
			if json.Unmarshal([]byte(details), &values) == nil {
				for _, v := range values {
					switch v.Kind {
					case "website", "profile_url", "im":
						if k := CanonicalKey(v.Value); k != "" {
							r.social = append(r.social, socialRef{k, "card"})
						}
					}
				}
			}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return loadSignatureLinks(ctx, db, snap)
}

// loadSignatureLinks adds the profile links found in at least two of a sender's email signatures,
// except those the user marked not right, to the identities with the sender's email key (people.md
// "Identifier matching").
func loadSignatureLinks(ctx context.Context, db *sql.DB, snap *snapshot) error {
	rows, err := db.QueryContext(ctx, `SELECT f.address, f.value FROM most_signature_field f
		WHERE f.type IN ('linkedin', 'x', 'github', 'website') AND f.count >= 2
		AND NOT EXISTS (SELECT 1 FROM most_signature_decision d
			WHERE d.address = f.address AND d.type = f.type AND d.value = f.value AND d.state = 'rejected')`)
	if err != nil {
		return err
	}
	defer rows.Close()
	links := map[string][]string{}
	for rows.Next() {
		var address, value string
		if err = rows.Scan(&address, &value); err != nil {
			return err
		}
		if k := CanonicalKey(value); k != "" {
			links[MatchEmail(address)] = append(links[MatchEmail(address)], k)
		}
	}
	if err = rows.Err(); err != nil || len(links) == 0 {
		return err
	}
	for i := range snap.idents {
		r := &snap.idents[i]
		for _, k := range r.Keys {
			address, ok := strings.CutPrefix(k, "email:")
			if !ok {
				continue
			}
			for _, link := range links[MatchEmail(address)] {
				r.social = append(r.social, socialRef{link, "signature"})
			}
		}
	}
	return nil
}

// socialReason says why a text link suggests a merge (people.md "Identifier matching").
func socialReason(ref socialRef) string {
	label := keyNetworkLabel(ref.key)
	switch ref.from {
	case "card":
		return label + " profile on their contact card"
	case "signature":
		return label + " profile in their email signature"
	}
	return "Same " + label + " account on GitHub"
}
