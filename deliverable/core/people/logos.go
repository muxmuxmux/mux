package people

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"most/core/logos"
	"most/core/store"
)

// Sender logos in the grouping (sender-logos.md): the people engine counts persons per email domain
// and applies the picture order when it computes each person's picture.

func loadLogoState(ctx context.Context, s *store.Store) (*logos.State, error) {
	auth, err := s.LoadAuthState(ctx)
	if err != nil {
		return nil, err
	}
	lg, err := s.SenderLogos(ctx)
	if err != nil {
		return nil, err
	}
	set, err := s.LogoSettings(ctx)
	if err != nil {
		return nil, err
	}
	return &logos.State{Auth: auth, Logos: lg, Settings: set, NowMS: time.Now().UnixMilli()}, nil
}

// emailAddrs are a person's email addresses: the native IDs of email identities and every email
// key of every identity, contact cards included.
func emailAddrs(snap *snapshot, members []int) []string {
	var out []string
	for _, i := range members {
		id := snap.idents[i]
		if strings.Contains(id.Ref.NativeID, "@") && !strings.Contains(id.Ref.NativeID, "/") {
			out = append(out, strings.ToLower(id.Ref.NativeID))
		}
		for _, k := range id.Keys {
			if v, ok := strings.CutPrefix(k, "email:"); ok {
				out = append(out, v)
			}
		}
	}
	return out
}

// bimiTargets are the authenticated, not blocked domains: each may have a BIMI logo.
func bimiTargets(st *logos.State) logos.Targets {
	var t logos.Targets
	if st.Auth == nil {
		return t
	}
	seen := map[string]bool{}
	for _, sa := range st.Auth.Senders {
		if sa.Result != "pass" || sa.OrgDomain == "" || seen[sa.OrgDomain] {
			continue
		}
		if d, ok := st.Auth.Domains[sa.OrgDomain]; ok && d.Blocked(st.NowMS) {
			continue
		}
		seen[sa.OrgDomain] = true
		t.BIMI = append(t.BIMI, sa.OrgDomain)
	}
	sort.Strings(t.BIMI)
	return t
}

// LogoTargets returns the domains a sender-logo lookup may be due for, as of the last
// recomputation: BIMI for authenticated domains, website icons for candidate domains.
func (e *Engine) LogoTargets() logos.Targets {
	e.mu.Lock()
	defer e.mu.Unlock()
	t := logos.Targets{BIMI: append([]string(nil), e.logoTargets.BIMI...), Favicon: append([]string(nil), e.logoTargets.Favicon...)}
	// Several brand senders of one domain each make it a target; it is looked up once.
	sort.Strings(t.Favicon)
	t.Favicon = slices.Compact(t.Favicon)
	return t
}

// PersonLogos works out what sender logos a person can show, with the domain counts of the last
// recomputation (sender-logos.md "Picture priority").
func (e *Engine) PersonLogos(ctx context.Context, personID int64) (logos.PersonLogos, store.LogoSettings, error) {
	st, err := loadLogoState(ctx, e.s)
	if err != nil {
		return logos.PersonLogos{}, store.LogoSettings{}, err
	}
	e.mu.Lock()
	st.DomainPersons = e.domainPersons
	e.mu.Unlock()
	rows, err := e.s.DB.QueryContext(ctx, `
		SELECT i.native_id, '' FROM most_person_identity pi JOIN most_identity i ON i.id = pi.identity_id
			WHERE pi.person_id = ? AND i.native_id LIKE '%@%' AND i.native_id NOT LIKE '%/%'
		UNION ALL
		SELECT k.value, 'key' FROM most_person_identity pi JOIN most_identity_key k ON k.identity_id = pi.identity_id
			WHERE pi.person_id = ? AND k.type = 'email'`, personID, personID)
	if err != nil {
		return logos.PersonLogos{}, store.LogoSettings{}, err
	}
	defer rows.Close()
	var addrs []string
	for rows.Next() {
		var v, kind string
		if err = rows.Scan(&v, &kind); err != nil {
			return logos.PersonLogos{}, store.LogoSettings{}, err
		}
		if kind == "key" {
			v = MatchEmail(v)
		}
		addrs = append(addrs, strings.ToLower(v))
	}
	if err = rows.Err(); err != nil {
		return logos.PersonLogos{}, store.LogoSettings{}, err
	}
	return st.ForPerson(addrs), st.Settings, nil
}
