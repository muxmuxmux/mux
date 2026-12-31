package people

import (
	"cmp"
	"context"
	"slices"

	"most/core/contactsync"
	"most/core/store"
)

// ContactSyncAuthorization limits stored decisions to the active, verified local pairing.
func (e *Engine) ContactSyncAuthorization(authorized func(device, peer string) bool) {
	e.contactSyncAuthorized.Store(&authorized)
}

func decisionRefs(op Op) (together, apart []Ref) {
	switch op.Kind {
	case OpMerge:
		return op.Args.Identities, nil
	case OpSplit:
		return op.Args.Off, op.Args.From
	default:
		return nil, nil
	}
}

func contactKeys(device, peer string, identities []store.ContactSyncIdentity) map[Ref]string {
	keys := make(map[Ref]string, len(identities))
	for _, i := range identities {
		keys[Ref{Network: i.Network, NativeID: i.NativeID}] = contactsync.IdentityKey(device, peer, i.Network, i.NativeID)
	}
	return keys
}

// An incomplete local edit makes its entire related component ineligible for export
// and ordered peer replay. Do not export an earlier merge without its later split.
func blockedContactRefs(ops []Op, eligible map[Ref]string, ordered bool) map[Ref]bool {
	blocked := map[Ref]bool{}
	for changed := true; changed; {
		changed = false
		for _, op := range ops {
			together, apart := decisionRefs(op)
			ineligible := func(ref Ref) bool { return eligible[ref] == "" || blocked[ref] }
			if !(ordered && len(together)+len(apart) > contactsync.MaxOrderedRefs) &&
				!slices.ContainsFunc(together, ineligible) && !slices.ContainsFunc(apart, ineligible) {
				continue
			}
			for _, refs := range [][]Ref{together, apart} {
				for _, ref := range refs {
					if !blocked[ref] {
						blocked[ref] = true
						changed = true
					}
				}
			}
		}
	}
	return blocked
}

func contactDecisionClock(op Op, previous int64) int64 {
	return max(previous+1, min(max(op.TS, op.Args.ContactClock), contactsync.MaxClock-1))
}

// ExportContactSync uses only decisions in the local user log. Received decisions never enter it.
func (e *Engine) ExportContactSync(ctx context.Context, device, peer string) (contactsync.Snapshot, error) {
	return e.exportContactSync(ctx, device, peer, false)
}

func (e *Engine) ExportOrderedContactSync(ctx context.Context, device, peer string) (contactsync.Snapshot, error) {
	return e.exportContactSync(ctx, device, peer, true)
}

func (e *Engine) exportContactSync(ctx context.Context, device, peer string, ordered bool) (contactsync.Snapshot, error) {
	// A concurrent response must not assign a newer revision to an older view of the user log.
	e.mu.Lock()
	defer e.mu.Unlock()
	ops, err := loadOps(ctx, e.s.DB)
	if err != nil {
		return contactsync.Snapshot{}, err
	}
	identities, err := e.s.ContactSyncIdentities(ctx)
	if err != nil {
		return contactsync.Snapshot{}, err
	}
	eligible := contactKeys(device, peer, identities)
	blocked := blockedContactRefs(ops, eligible, ordered)
	keys := func(refs []Ref) []string {
		var out []string
		for _, ref := range refs {
			out = append(out, eligible[ref])
		}
		slices.Sort(out)
		return out
	}
	decisions := []contactsync.Decision{}
	var clock int64
	for _, op := range ops {
		together, apart := decisionRefs(op)
		if len(together)+len(apart) < 2 {
			continue
		}
		if ordered {
			clock = contactDecisionClock(op, clock)
		}
		isBlocked := func(ref Ref) bool { return blocked[ref] }
		if slices.ContainsFunc(together, isBlocked) || slices.ContainsFunc(apart, isBlocked) {
			continue
		}
		decisions = append(decisions, contactsync.Decision{Together: keys(together), ApartFrom: keys(apart), Clock: clock})
	}
	if ordered {
		return e.s.ExportOrderedContactSync(ctx, device, peer, decisions)
	}
	return e.s.ExportContactSync(ctx, device, peer, decisions)
}

// ContactSyncStatus returns the actual count of unresolved decisions for each authorized peer.
func (e *Engine) ContactSyncStatus(ctx context.Context) (map[string]int, error) {
	local, err := loadOps(ctx, e.s.DB)
	if err != nil {
		return nil, err
	}
	_, pending, err := e.contactSyncOps(ctx, local)
	return pending, err
}

func (e *Engine) contactSyncOps(ctx context.Context, local []Op) ([]Op, map[string]int, error) {
	authorized := e.contactSyncAuthorized.Load()
	if authorized == nil {
		return local, nil, nil
	}
	peers, err := e.s.ContactSyncPeers(ctx)
	if err != nil {
		return nil, nil, err
	}
	peers = slices.DeleteFunc(peers, func(p store.ContactSyncPeer) bool {
		return !(*authorized)(p.Device, p.ID) || p.Received == nil || len(p.Received.Decisions) == 0
	})
	if len(peers) == 0 {
		return local, nil, nil
	}
	identities, err := e.s.ContactSyncIdentities(ctx)
	if err != nil {
		return nil, nil, err
	}
	effective, pending := resolveContactSync(local, peers, identities)
	return effective, pending, nil
}

type resolvedContactDecision struct {
	peer     string
	op       Op
	refs     []Ref
	keys     []string
	clock    int64
	index    int
	complete bool
}

type orderedContactOp struct {
	op     Op
	origin string
	clock  int64
	index  int
}

func resolveContactSync(local []Op, peers []store.ContactSyncPeer, identities []store.ContactSyncIdentity) ([]Op, map[string]int) {
	if len(peers) == 0 {
		return local, nil
	}
	device := peers[0].Device
	localRefs := map[Ref]bool{}
	for _, op := range local {
		together, apart := decisionRefs(op)
		for _, refs := range [][]Ref{together, apart} {
			for _, ref := range refs {
				localRefs[ref] = true
			}
		}
	}
	// The scope of a local decision is independent of the particular pairing's tag.
	blocked := blockedContactRefs(local, contactKeys(device, peers[0].ID, identities), true)
	type owner struct {
		peer   string
		legacy bool
	}
	owners := map[Ref]owner{}
	var decisions []resolvedContactDecision
	for _, peer := range peers {
		byKey := make(map[string]Ref, len(identities))
		for ref, key := range contactKeys(peer.Device, peer.ID, identities) {
			if key != "" {
				byKey[key] = ref
			}
		}
		for index, wire := range peer.Received.Decisions {
			decision := resolvedContactDecision{peer: peer.ID, complete: true, clock: wire.Clock, index: index}
			legacy := peer.Received.Version == contactsync.Version
			resolve := func(keys []string) []Ref {
				var refs []Ref
				for _, key := range keys {
					ref, ok := byKey[key]
					decision.keys = append(decision.keys, key)
					if !ok {
						decision.complete = false
						continue
					}
					refs = append(refs, ref)
					decision.refs = append(decision.refs, ref)
					prior := owners[ref]
					if (legacy && localRefs[ref]) || (prior.peer != "" && prior.peer != peer.ID && (legacy || prior.legacy)) {
						blocked[ref] = true
					}
					owners[ref] = owner{peer: peer.ID, legacy: legacy || prior.legacy}
				}
				slices.SortFunc(refs, compareContactRefs)
				return refs
			}
			together, apart := resolve(wire.Together), resolve(wire.ApartFrom)
			decision.op = Op{Kind: OpMerge, Args: OpArgs{Identities: together}}
			if len(wire.ApartFrom) != 0 {
				decision.op = Op{Kind: OpSplit, Args: OpArgs{Off: together, From: apart}}
			}
			decisions = append(decisions, decision)
		}
	}

	blockedKeys := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for i := range decisions {
			d := &decisions[i]
			if d.complete && !slices.ContainsFunc(d.refs, func(ref Ref) bool { return blocked[ref] }) &&
				!slices.ContainsFunc(d.keys, func(key string) bool { return blockedKeys[key] }) {
				continue
			}
			d.complete = false
			for _, ref := range d.refs {
				if !blocked[ref] {
					blocked[ref] = true
					changed = true
				}
			}
			for _, key := range d.keys {
				if !blockedKeys[key] {
					blockedKeys[key] = true
					changed = true
				}
			}
		}
	}
	var legacy []Op
	var ordered []orderedContactOp
	pending := map[string]int{}
	for _, d := range decisions {
		switch {
		case !d.complete:
			pending[d.peer]++
		case d.clock == 0:
			legacy = append(legacy, d.op)
		default:
			ordered = append(ordered, orderedContactOp{op: d.op, origin: d.peer, clock: d.clock, index: d.index})
		}
	}
	if len(ordered) == 0 {
		return append(legacy, local...), pending
	}
	var clock int64
	for index, op := range local {
		if op.Kind != OpMerge && op.Kind != OpSplit {
			legacy = append(legacy, op)
			continue
		}
		clock = contactDecisionClock(op, clock)
		ordered = append(ordered, orderedContactOp{op: op, origin: device, clock: clock, index: index})
	}
	slices.SortFunc(ordered, func(a, b orderedContactOp) int {
		// Exact clock ties replay merges first so an equally ordered split keeps its sides apart.
		return cmp.Or(cmp.Compare(a.clock, b.clock), cmp.Compare(a.op.Kind, b.op.Kind),
			cmp.Compare(a.origin, b.origin), cmp.Compare(a.index, b.index))
	})
	for _, op := range ordered {
		legacy = append(legacy, op.op)
	}
	return legacy, pending
}

func compareContactRefs(a, b Ref) int {
	return cmp.Or(cmp.Compare(a.Network, b.Network), cmp.Compare(a.NativeID, b.NativeID))
}
