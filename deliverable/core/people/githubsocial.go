package people

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"strings"
)

// GitHub profile suggestions (people.md "Suggestions", github.md "Matching"): a GitHub profile's
// Twitter username or social account that equals another identity's handle on that network is
// suggested, never linked automatically: the URL is text the person typed.

// socialNetworks maps a host to the network whose handle a profile URL names, and its label.
var socialNetworks = map[string][2]string{
	"x.com": {"x", "X"}, "twitter.com": {"x", "X"}, "www.x.com": {"x", "X"}, "www.twitter.com": {"x", "X"}, "mobile.twitter.com": {"x", "X"},
	"instagram.com": {"instagram", "Instagram"}, "www.instagram.com": {"instagram", "Instagram"},
	"linkedin.com": {"linkedin", "LinkedIn"}, "www.linkedin.com": {"linkedin", "LinkedIn"},
	"reddit.com": {"reddit", "Reddit"}, "www.reddit.com": {"reddit", "Reddit"}, "old.reddit.com": {"reddit", "Reddit"},
}

var socialLabels = map[string]string{"x": "X", "instagram": "Instagram", "linkedin": "LinkedIn", "reddit": "Reddit"}

// socialKey turns a profile URL into "<network>:<handle>", or "".
func socialKey(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	nw, ok := socialNetworks[strings.ToLower(u.Hostname())]
	if !ok {
		return ""
	}
	parts := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	switch {
	case nw[0] == "linkedin" && len(parts) >= 2 && parts[0] == "in":
		return "linkedin:" + strings.ToLower(parts[1])
	case nw[0] == "reddit" && len(parts) >= 2 && (parts[0] == "user" || parts[0] == "u"):
		return "reddit:" + strings.ToLower(parts[1])
	case (nw[0] == "x" || nw[0] == "instagram") && len(parts) >= 1:
		return nw[0] + ":" + strings.ToLower(strings.TrimPrefix(parts[0], "@"))
	}
	return ""
}

// loadSocial reads each identity's handle and, for GitHub identities, the social accounts of
// their profile.
func loadSocial(ctx context.Context, db *sql.DB, snap *snapshot) error {
	rows, err := db.QueryContext(ctx, `SELECT id, network, COALESCE(json_extract(extra, '$.handle'), ''), COALESCE(json_extract(extra, '$.github'), '')
		FROM most_identity WHERE json_valid(extra) AND (json_extract(extra, '$.handle') IS NOT NULL OR (network = 'github' AND json_extract(extra, '$.github') IS NOT NULL))`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var network, handle, gh string
		if err = rows.Scan(&id, &network, &handle, &gh); err != nil {
			return err
		}
		i, ok := snap.byID[id]
		if !ok {
			continue
		}
		r := &snap.idents[i]
		if h := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(handle), "@")); h != "" {
			if _, rest, found := strings.Cut(h, ":"); found && rest != "" {
				h = rest // "instagram:alice" is the handle "alice"
			}
			r.handle = network + ":" + h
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
					r.social = append(r.social, "x:"+t)
				}
				for _, s := range p.Social {
					if k := socialKey(s.URL); k != "" {
						r.social = append(r.social, k)
					}
				}
			}
		}
	}
	return rows.Err()
}
