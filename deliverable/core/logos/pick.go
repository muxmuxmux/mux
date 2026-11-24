package logos

import (
	"sort"
	"strings"

	"most/core/store"
)

// The domain heuristic and the picture order (sender-logos.md "The domain heuristic",
// "Picture priority").

// State is what the picture order needs besides the person: the kept verdicts, the cached lookups,
// the switches and the number of persons per organisational domain.
type State struct {
	Auth     *store.AuthState
	Logos    map[string]map[string]*store.SenderLogo
	Settings store.LogoSettings
	NowMS    int64
	// DomainPersons counts the distinct persons with an email address on each organisational domain.
	DomainPersons map[string]int
}

// Favicon eligibility reasons.
const (
	FaviconEligible        = "eligible"
	FaviconNoDomain        = "no_domain"
	FaviconConflict        = "conflict"
	FaviconShared          = "shared"
	FaviconUnauthenticated = "unauthenticated"
)

// PersonLogos is what a person can show as a sender logo.
type PersonLogos struct {
	// BIMI is the logo of the person's most recently authenticated domain with a valid one: what
	// the picker offers to pin, shared domain or not.
	BIMI *store.SenderLogo
	// AutoBIMI is the logo of the most recently authenticated single-person domain with a valid one:
	// the only BIMI logo shown without a pin (sender-logos.md "Picture priority").
	AutoBIMI *store.SenderLogo
	// Domain is the person's only organisational email domain ("" with none or several).
	Domain string
	// FaviconStatus is FaviconEligible or why the person cannot have a website icon.
	FaviconStatus string
	// Favicon is the cached website icon lookup of Domain, when eligible and looked up.
	Favicon *store.SenderLogo
	// Authenticated are the person's authenticated, not blocked organisational domains.
	Authenticated []string
}

// EmailDomains returns the distinct organisational domains of email addresses.
func EmailDomains(addrs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range addrs {
		if d := OrgDomain(DomainOf(a)); d != "" && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}

// CountDomainPersons counts, per organisational domain, the persons (each a list of email
// addresses) with an address on it; a person counts once per domain.
func CountDomainPersons(persons [][]string) map[string]int {
	out := map[string]int{}
	for _, addrs := range persons {
		for _, d := range EmailDomains(addrs) {
			out[d]++
		}
	}
	return out
}

// ForPerson works out a person's sender logos from all their email addresses (identity addresses
// and contact-card emails alike); only addresses with a kept verdict can authenticate.
func (s *State) ForPerson(addrs []string) PersonLogos {
	var pl PersonLogos
	authTS := map[string]int64{}
	if s.Auth != nil {
		for _, a := range addrs {
			sa, ok := s.Auth.Senders[strings.ToLower(a)]
			if !ok || sa.Result != "pass" || sa.OrgDomain == "" {
				continue
			}
			if d, ok := s.Auth.Domains[sa.OrgDomain]; ok && d.Blocked(s.NowMS) {
				continue
			}
			if sa.TS >= authTS[sa.OrgDomain] {
				authTS[sa.OrgDomain] = sa.TS
			}
		}
	}
	for d := range authTS {
		pl.Authenticated = append(pl.Authenticated, d)
	}
	// Most recent first, then by name for a stable order.
	sort.Slice(pl.Authenticated, func(i, j int) bool {
		a, b := pl.Authenticated[i], pl.Authenticated[j]
		if authTS[a] != authTS[b] {
			return authTS[a] > authTS[b]
		}
		return a < b
	})
	for _, d := range pl.Authenticated {
		l := s.Logos[store.LogoBIMI][d]
		if !l.Usable() {
			continue
		}
		if pl.BIMI == nil {
			pl.BIMI = l
		}
		if pl.AutoBIMI == nil && s.DomainPersons[d] == 1 {
			pl.AutoBIMI = l
		}
	}
	domains := EmailDomains(addrs)
	switch {
	case len(domains) == 0:
		pl.FaviconStatus = FaviconNoDomain
	case len(domains) > 1:
		pl.FaviconStatus = FaviconConflict
	case s.DomainPersons[domains[0]] > 1:
		pl.Domain, pl.FaviconStatus = domains[0], FaviconShared
	case authTS[domains[0]] == 0:
		pl.Domain, pl.FaviconStatus = domains[0], FaviconUnauthenticated
	default:
		pl.Domain, pl.FaviconStatus = domains[0], FaviconEligible
		pl.Favicon = s.Logos[store.LogoFavicon][domains[0]]
	}
	return pl
}

// Pinned logo choices (data-model.md "Chosen photo").
const (
	PinBIMI     = "bimi"
	PinFavicon  = "favicon"
	PinInitials = "initials"
)

// Pick applies the picture order: the pinned choice (pinned is "", "photo" with pinnedAvatar the
// chosen identity's or own picture, or a Pin* logo), then the contact or network photo (auto), then
// the BIMI logo of a single-person domain while BIMI is on, then the website icon while website
// icons are on and the domain is a candidate, then initials (""). A pinned BIMI logo may be of a
// shared domain. A pinned choice that is not available falls through.
func Pick(pinned, pinnedAvatar, auto string, pl PersonLogos, set store.LogoSettings) string {
	switch pinned {
	case "photo":
		if pinnedAvatar != "" {
			return pinnedAvatar
		}
	case PinInitials:
		return ""
	case PinBIMI:
		if set.BIMI && pl.BIMI.Usable() {
			return pl.BIMI.Blob
		}
	case PinFavicon:
		if pl.FaviconStatus == FaviconEligible && pl.Favicon.Usable() {
			return pl.Favicon.Blob
		}
	}
	if auto != "" {
		return auto
	}
	if set.BIMI && pl.AutoBIMI.Usable() {
		return pl.AutoBIMI.Blob
	}
	if set.Favicon && pl.FaviconStatus == FaviconEligible && pl.Favicon.Usable() {
		return pl.Favicon.Blob
	}
	return ""
}

// Targets are the domains due a lookup: BIMI for every authenticated, not blocked domain, and
// website icons for the candidate domains of authenticated senders.
type Targets struct {
	BIMI    []string
	Favicon []string
}
