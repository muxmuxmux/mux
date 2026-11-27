package people

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxAvatarReferences = 4096
	maxAvatarChecks     = 120000
	avatarMatchWindow   = 180 * time.Millisecond
)

// AvatarIndex holds fingerprints of verified local avatar blobs. A lookup never opens a file.
type AvatarIndex struct {
	load   func(context.Context, string, int64) ([]byte, error)
	wake   chan struct{}
	workMu sync.Mutex
	mu     sync.Mutex

	generation uint64
	revision   uint64
	owners     []avatarOwner
	cache      map[string]avatarResult
	pending    []string
	pairs      [][2]int64
	ready      bool
}

type avatarOwner struct {
	hash    string
	person  int64
	network string
}

type avatarResult struct {
	fingerprint avatarFingerprint
	valid       bool
	unavailable bool
}

func NewAvatarIndex(load func(context.Context, string, int64) ([]byte, error)) *AvatarIndex {
	return &AvatarIndex{load: load, wake: make(chan struct{}, 1), cache: map[string]avatarResult{}}
}

func (i *AvatarIndex) Wake() <-chan struct{} { return i.wake }

// Revision changes whenever photo evidence is added or removed.
func (i *AvatarIndex) Revision() uint64 {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.revision
}

// RetryUnavailable lets an explicit refresh revisit blobs missing in an earlier pass.
func (i *AvatarIndex) RetryUnavailable() {
	i.mu.Lock()
	defer i.mu.Unlock()
	var retried bool
	for hash, result := range i.cache {
		if result.unavailable {
			delete(i.cache, hash)
			i.pending = append(i.pending, hash)
			retried = true
		}
	}
	if retried {
		i.generation++
		i.clearPairs()
		i.ready = false
		slices.Sort(i.pending)
		i.wakeWorker()
	}
}

func (i *AvatarIndex) clearPairs() {
	if len(i.pairs) != 0 {
		i.revision++
	}
	i.pairs = nil
}

func (i *AvatarIndex) wakeWorker() {
	select {
	case i.wake <- struct{}{}:
	default:
	}
}

func avatarBlobHash(uri string) string {
	hash, ok := strings.CutPrefix(uri, "mxc://most.local/")
	if !ok || len(hash) != sha256.Size*2 {
		return ""
	}
	for _, ch := range hash {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return ""
		}
	}
	return hash
}

// observe replaces the current eligible roster. Results only apply to the roster that the
// background worker has completely checked, so a newly observed third owner cannot be missed.
func (i *AvatarIndex) observe(owners []avatarOwner) [][2]int64 {
	i.mu.Lock()
	defer i.mu.Unlock()
	if slices.Equal(owners, i.owners) {
		return i.pairs
	}
	i.generation++
	i.clearPairs()
	i.owners, i.ready = owners, len(owners) == 0
	i.pending = nil
	// Retain cached evidence for still-observed hashes and bound discarded cache state.
	keep := make(map[string]avatarResult, len(owners))
	last := ""
	for _, owner := range owners {
		if owner.hash == last {
			continue
		}
		hash := owner.hash
		last = hash
		if result, cached := i.cache[hash]; cached {
			keep[hash] = result
		} else {
			i.pending = append(i.pending, hash)
		}
	}
	i.cache = keep
	if !i.ready {
		i.wakeWorker()
	}
	return nil
}

// Work reads a bounded batch off the foreground path. It reports a complete new pair set
// and whether there is still work. The deadline is checked between bounded file operations.
func (i *AvatarIndex) Work(ctx context.Context, maxFiles int, budget time.Duration) (changed, pending bool) {
	i.workMu.Lock()
	defer i.workMu.Unlock()
	deadline := time.Now().Add(budget)
	for {
		if ctx.Err() != nil || time.Now().After(deadline) {
			return false, ctx.Err() == nil
		}
		i.mu.Lock()
		if i.ready || len(i.owners) == 0 {
			i.mu.Unlock()
			return false, false
		}
		generation := i.generation
		if len(i.pending) == 0 {
			if time.Until(deadline) < avatarMatchWindow {
				i.mu.Unlock()
				return false, true
			}
			owners, results := i.owners, maps.Clone(i.cache)
			i.mu.Unlock()
			pairs, complete := avatarPairs(ctx, time.Now().Add(avatarMatchWindow), owners, results)
			i.mu.Lock()
			defer i.mu.Unlock()
			if ctx.Err() != nil {
				return false, false
			}
			if generation != i.generation {
				return false, true
			}
			if !complete {
				// Matching itself is bounded. On a dense or slow cohort, fail closed.
				pairs = nil
			}
			i.pairs, i.ready = pairs, true
			if len(pairs) > 0 {
				i.revision++
			}
			return len(pairs) > 0, false
		}
		if maxFiles == 0 {
			i.mu.Unlock()
			return false, true
		}
		hash := i.pending[0]
		i.mu.Unlock()
		result := avatarResult{unavailable: true}
		raw, err := i.load(ctx, hash, MaxSuggestionAvatarBytes)
		if err == nil && len(raw) <= MaxSuggestionAvatarBytes {
			digest := sha256.Sum256(raw)
			if hex.EncodeToString(digest[:]) == hash {
				result.unavailable = false
				result.fingerprint, result.valid = fingerprintAvatar(raw)
			}
		}
		if ctx.Err() != nil {
			return false, false
		}
		i.mu.Lock()
		if at, needed := slices.BinarySearch(i.pending, hash); needed {
			i.cache[hash] = result
			i.pending = slices.Delete(i.pending, at, at+1)
		}
		i.mu.Unlock()
		maxFiles--
	}
}

type avatarIdentitySource struct {
	person           int64
	network          string
	multipleNetworks bool
}

type avatarSources struct {
	owners [2]avatarIdentitySource
	shared bool
}

func (s *avatarSources) add(person int64, network string) {
	for i := range s.owners {
		owner := &s.owners[i]
		if owner.person == 0 {
			*owner = avatarIdentitySource{person: person, network: network}
			return
		}
		if owner.person == person {
			owner.multipleNetworks = owner.multipleNetworks || owner.network != network
			return
		}
	}
	s.shared = true
}

func (s avatarSources) crossesNetwork(t avatarSources) bool {
	if s.shared || t.shared {
		return false
	}
	for _, a := range s.owners {
		for _, b := range t.owners {
			if a.person != 0 && b.person != 0 && a.person != b.person &&
				(a.network != b.network || a.multipleNetworks || b.multipleNetworks) {
				return true
			}
		}
	}
	return false
}

type avatarFamily struct {
	people    avatarSources
	supported bool
}

// avatarPairs joins near-hash families across all distinct current owners. An exact hash or
// direct near-hash edge must supply cross-network evidence, and a family shared by three or
// more people supplies no evidence.
func avatarPairs(ctx context.Context, deadline time.Time, owners []avatarOwner, cache map[string]avatarResult) ([][2]int64, bool) {
	var fingerprints []avatarFingerprint
	var sources []avatarSources
	lastHash := ""
	for _, owner := range owners {
		if result := cache[owner.hash]; result.valid {
			if owner.hash != lastHash {
				lastHash = owner.hash
				fingerprints = append(fingerprints, result.fingerprint)
				sources = append(sources, avatarSources{})
			}
			sources[len(sources)-1].add(owner.person, owner.network)
		}
	}
	parent := make([]int, len(fingerprints))
	supported := make([]bool, len(fingerprints))
	for j := range parent {
		parent[j] = j
		supported[j] = sources[j].crossesNetwork(sources[j])
	}
	find := func(j int) int {
		for parent[j] != j {
			parent[j] = parent[parent[j]]
			j = parent[j]
		}
		return j
	}
	// With at most five unequal bits, at least one of these six ten-bit bands agrees.
	var bands [6 * 1024][]int
	seen := map[[2]int]bool{}
	checks := 0
	for j, fp := range fingerprints {
		if ctx.Err() != nil || time.Now().After(deadline) {
			return nil, false
		}
		for n := range 6 {
			key := n*1024 + int(fp.gradient>>uint(n*10)&1023)
			for _, k := range bands[key] {
				checks++
				if checks > maxAvatarChecks {
					return nil, false
				}
				pair := [2]int{k, j}
				if seen[pair] {
					continue
				}
				seen[pair] = true
				if closeAvatar(fp, fingerprints[k]) {
					parent[find(j)] = find(k)
					supported[j] = supported[j] || sources[j].crossesNetwork(sources[k])
				}
			}
			bands[key] = append(bands[key], j)
		}
	}
	families := map[int]*avatarFamily{}
	for j, evidence := range sources {
		root := find(j)
		family := families[root]
		if family == nil {
			family = &avatarFamily{}
			families[root] = family
		}
		family.supported = family.supported || supported[j]
		family.people.shared = family.people.shared || evidence.shared
		for _, source := range evidence.owners {
			if source.person != 0 {
				family.people.add(source.person, source.network)
			}
		}
	}
	var pairs [][2]int64
	for _, family := range families {
		a, b := family.people.owners[0].person, family.people.owners[1].person
		if b != 0 && !family.people.shared && family.supported {
			pairs = append(pairs, [2]int64{min(a, b), max(a, b)})
		}
	}
	slices.SortFunc(pairs, compareAvatarPairs)
	return slices.Compact(pairs), true
}

func compareAvatarPairs(a, b [2]int64) int {
	if a[0] != b[0] {
		if a[0] < b[0] {
			return -1
		}
		return 1
	}
	if a[1] < b[1] {
		return -1
	}
	if a[1] > b[1] {
		return 1
	}
	return 0
}

func sortedAvatarOwners(in []avatarOwner) []avatarOwner {
	slices.SortFunc(in, func(a, b avatarOwner) int {
		if c := cmp.Compare(a.hash, b.hash); c != 0 {
			return c
		}
		if c := cmp.Compare(a.person, b.person); c != 0 {
			return c
		}
		return cmp.Compare(a.network, b.network)
	})
	return slices.Compact(in)
}

func avatarIdentityNetwork(network string) bool {
	switch network {
	case "whatsapp", "telegram", "signal", "messenger", "instagram", "gmessages", "googlechat",
		"discord", "matrix", "slack", "linkedin", "x", "reddit", "line", "irc", "xmpp",
		"gmail", "outlook", "imap", "pop3":
		return true
	default:
		return false
	}
}
