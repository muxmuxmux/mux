package people

import (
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

// ExportContactSync uses only decisions in the local user log. Received decisions never enter it.
func (e *Engine) ExportContactSync(ctx context.Context, device, peer string) (contactsync.Snapshot, error) {
	ops, err := loadOps(ctx, e.s.DB)
	if err != nil {
		return contactsync.Snapshot{}, err
	}
	identities, err := e.s.ContactSyncIdentities(ctx)
	if err != nil {
		return contactsync.Snapshot{}, err
	}
	eligible := make(map[Ref]string, len(identities))
	for _, i := range identities {
		eligible[Ref{Network: i.Network, NativeID: i.NativeID}] = contactsync.IdentityKey(device, peer, i.Network, i.NativeID)
	}
	keys := func(refs []Ref) ([]string, bool) {
		var out []string
		for _, ref := range refs {
			key := eligible[ref]
			if key == "" {
				return nil, false
			}
			out = append(out, key)
		}
		slices.Sort(out)
		return out, true
	}
	decisions := []contactsync.Decision{}
	blocked := map[Ref]bool{}
	for changed := true; changed; {
		changed = false
		for _, op := range ops {
			together, apart := decisionRefs(op)
			ineligible := func(ref Ref) bool { return eligible[ref] == "" || blocked[ref] }
			if !slices.ContainsFunc(together, ineligible) && !slices.ContainsFunc(apart, ineligible) {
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
	for _, op := range ops {
		together, apart := decisionRefs(op)
		isBlocked := func(ref Ref) bool { return blocked[ref] }
		if len(together)+len(apart) < 2 || slices.ContainsFunc(together, isBlocked) || slices.ContainsFunc(apart, isBlocked) {
			continue
		}
		first, togetherOK := keys(together)
		second, apartOK := keys(apart)
		if togetherOK && apartOK {
			decisions = append(decisions, contactsync.Decision{Together: first, ApartFrom: second})
		}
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
		return nil, nil, nil
	}
	peers, err := e.s.ContactSyncPeers(ctx)
	if err != nil {
		return nil, nil, err
	}
	peers = slices.DeleteFunc(peers, func(p store.ContactSyncPeer) bool {
		return !(*authorized)(p.Device, p.ID) || p.Received == nil || len(p.Received.Decisions) == 0
	})
	if len(peers) == 0 {
		return nil, nil, nil
	}
	identities, err := e.s.ContactSyncIdentities(ctx)
	if err != nil {
		return nil, nil, err
	}
	remote, pending := resolveContactSync(local, peers, identities)
	return remote, pending, nil
}

type resolvedContactDecision struct {
	peer     string
	op       Op
	refs     []Ref
	keys     []string
	complete bool
}

// A local decision or a second peer touching a component leaves it for review. Holding the
// whole component prevents an earlier merge from taking effect while a later split is pending.
func resolveContactSync(local []Op, peers []store.ContactSyncPeer, identities []store.ContactSyncIdentity) ([]Op, map[string]int) {
	owners := map[Ref]string{}
	for _, op := range local {
		together, apart := decisionRefs(op)
		for _, refs := range [][]Ref{together, apart} {
			for _, ref := range refs {
				owners[ref] = "local"
			}
		}
	}
	blocked := map[Ref]bool{}
	var decisions []resolvedContactDecision
	for _, peer := range peers {
		byKey := make(map[string]Ref, len(identities))
		for _, i := range identities {
			if key := contactsync.IdentityKey(peer.Device, peer.ID, i.Network, i.NativeID); key != "" {
				byKey[key] = Ref{Network: i.Network, NativeID: i.NativeID}
			}
		}
		for _, wire := range peer.Received.Decisions {
			decision := resolvedContactDecision{peer: peer.ID, complete: true}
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
					if prior := owners[ref]; prior != "" && prior != peer.ID {
						blocked[ref] = true
					}
					owners[ref] = peer.ID
				}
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
			for _, key := range d.keys {
				if !blockedKeys[key] {
					blockedKeys[key] = true
					changed = true
				}
			}
		}
	}
	var accepted []Op
	pending := map[string]int{}
	for _, d := range decisions {
		if d.complete {
			accepted = append(accepted, d.op)
		} else {
			pending[d.peer]++
		}
	}
	return accepted, pending
}
