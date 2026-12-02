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
	return rows.Err()
}

// socialReason says why a text link suggests a merge (people.md "Identifier matching").
func socialReason(ref socialRef) string {
	label := keyNetworkLabel(ref.key)
	if ref.from == "card" {
		return label + " profile on their contact card"
	}
	return "Same " + label + " account on GitHub"
}
