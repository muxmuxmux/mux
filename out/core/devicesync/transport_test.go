package devicesync

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"most/core/followupsync"
)

const testAddress = "127.0.0.1"

type testProjection struct {
	mu          sync.Mutex
	saved       []byte
	source      []string
	progress    string
	mirrored    map[string][]string
	failSave    atomic.Bool
	allowed     atomic.Bool
	block       atomic.Pointer[func(context.Context) error]
	beforeApply atomic.Pointer[func(context.Context, Batch[string]) error]
	liveText    *LiveTextOptions[string]
	account     func(context.Context, string, string, AccountHistoryQuery) (Batch[string], error)
}

func testHistory(source ...string) *testProjection {
	p := &testProjection{source: source, mirrored: make(map[string][]string)}
	p.allowed.Store(true)
	return p
}

func (p *testProjection) open(t *testing.T) *Node[string] {
	t.Helper()
	return p.openWithChat(t, nil)
}

func (p *testProjection) openWithChat(t *testing.T, chat *ChatOptions) *Node[string] {
	t.Helper()
	return p.openWithData(t, chat, nil)
}

func (p *testProjection) openWithData(t *testing.T, chat *ChatOptions, contacts *ContactOptions) *Node[string] {
	t.Helper()
	return p.openWithOwnDeviceChats(t, chat, contacts, nil)
}

func (p *testProjection) openWithOwnDeviceChats(t *testing.T, chat *ChatOptions, contacts *ContactOptions, own func([]string), followups ...*FollowupOptions) *Node[string] {
	t.Helper()
	var followupOptions *FollowupOptions
	if len(followups) != 0 {
		followupOptions = followups[0]
	}
	return p.openWithDatasets(t, chat, contacts, own, followupOptions, nil)
}

func (p *testProjection) openWithDatasets(t *testing.T, chat *ChatOptions, contacts *ContactOptions, own func([]string),
	followups *FollowupOptions, analyzer *AnalyzerOwnershipOptions, pins ...*ChatPinOptions) *Node[string] {
	t.Helper()
	var pinOptions *ChatPinOptions
	if len(pins) > 0 {
		pinOptions = pins[0]
	}
	node, err := newNode(t.Context(), Options[string]{
		Chat: chat, Contacts: contacts, OwnDeviceChats: own, Followups: followups, AnalyzerOwnership: analyzer, ChatPins: pinOptions,
		LiveText:       p.liveText,
		AccountHistory: p.account,
		Load: func() ([]byte, error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			return bytes.Clone(p.saved), nil
		},
		Save: func(data []byte) error {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.failSave.Load() {
				return &os.PathError{Op: "write", Path: "fixture", Err: errors.New("fixture disk full")}
			}
			p.saved = bytes.Clone(data)
			return nil
		},
		Allow: p.allowed.Load,
		Export: func(ctx context.Context, after int64, limit int) (Batch[string], error) {
			if hook := p.block.Load(); hook != nil {
				if err := (*hook)(ctx); err != nil {
					return Batch[string]{}, err
				}
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			if after < 0 || after > int64(len(p.source)) {
				return Batch[string]{}, errors.New("cursor outside fixture")
			}
			cursor := min(int(after)+limit, len(p.source))
			batch := Batch[string]{
				Generation: "fixture", After: after, Cursor: int64(cursor),
				More: cursor < len(p.source), Changes: append([]string(nil), p.source[after:cursor]...),
				Progress: p.progress,
			}
			return batch, nil
		},
		Cursor: func(_ context.Context, id string) (int64, error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			return int64(len(p.mirrored[id])), nil
		},
		Apply: func(ctx context.Context, id string, batch Batch[string]) error {
			if hold := p.beforeApply.Load(); hold != nil {
				if err := (*hold)(ctx, batch); err != nil {
					return err
				}
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			if err := ctx.Err(); err != nil {
				return err
			}
			if batch.Generation != "fixture" || batch.After != int64(len(p.mirrored[id])) {
				return errors.New("duplicate or invalid fixture")
			}
			p.mirrored[id] = append(p.mirrored[id], batch.Changes...)
			return nil
		},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(node.Close)
	return node
}

func (p *testProjection) count(id string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.mirrored[id])
}

func (p *testProjection) add(record string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.source = append(p.source, record)
}

func await(t *testing.T, condition func() bool) {
	t.Helper()
	timeout := time.NewTimer(5 * time.Second)
	defer timeout.Stop()
	step := time.NewTicker(10 * time.Millisecond)
	defer step.Stop()
	for !condition() {
		select {
		case <-step.C:
		case <-timeout.C:
			t.Fatal("timed out waiting for paired history")
		}
	}
}

func pairedFixtures(t *testing.T, a, b *Node[string]) (Preview, Peer) {
	t.Helper()
	invite, err := a.Invite("Test Desktop", testAddress)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := b.Preview(invite.Invite)
	if err != nil || preview.Fingerprint != invite.Fingerprint || preview.Name != "Test Desktop" {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	peer, err := b.Pair(t.Context(), "Test Phone", invite.Invite, testAddress)
	if err != nil || peer.ID != preview.Fingerprint {
		t.Fatalf("pair = %+v, %v", peer, err)
	}
	if a.Status().InviteActive {
		t.Fatal("used invite is still active")
	}
	return preview, a.Status().Peers[0]
}

func TestPairedHistoryReplicatesBothWaysAndResumes(t *testing.T) {
	desktopHistory := testHistory("desktop initial")
	phoneHistory := testHistory("phone initial")
	for i := range maxBatchRecords + 4 {
		desktopHistory.add(fmt.Sprint("fixture ", i))
	}
	desktop, phone := desktopHistory.open(t), phoneHistory.open(t)
	desktopInvite, phonePeer := pairedFixtures(t, desktop, phone)
	await(t, func() bool {
		return desktopHistory.count(phonePeer.ID) == 1 &&
			phoneHistory.count(desktopInvite.Fingerprint) == maxBatchRecords+5
	})
	phone.Close()
	desktopHistory.add("desktop while the phone was closed")
	phone = phoneHistory.open(t)
	await(t, func() bool {
		return phoneHistory.count(desktopInvite.Fingerprint) == maxBatchRecords+6
	})
	if state := phone.Status(); state.Listener != "listening" || state.Address != "" {
		t.Fatal("a restarted peer should report its bound listener independently of its invitation address")
	}
	phoneHistory.add("phone live")
	if err := desktop.Sync(phonePeer.ID); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool {
		return desktopHistory.count(phonePeer.ID) == 2
	})
	if len(phone.Status().Peers) != 1 || phone.Status().Peers[0].ID != desktopInvite.Fingerprint {
		t.Fatal("paired device identity did not survive a restart")
	}
}

func TestPairedPeerStatusUsesFixedTransportFailures(t *testing.T) {
	for _, test := range []struct {
		err  error
		want string
		dial bool
	}{
		{syscall.ECONNREFUSED, "peer_refused", true},
		{syscall.EHOSTUNREACH, "peer_no_route", true},
		{context.DeadlineExceeded, "peer_timed_out", true},
		{ErrUntrusted, "peer_untrusted", false},
		{errors.New("private socket detail"), peerDisconnected, true},
	} {
		wrapped := peerDialError(&net.OpError{Op: "dial", Err: test.err})
		if !errors.Is(wrapped, ErrUnavailable) && !errors.Is(wrapped, ErrUntrusted) {
			t.Fatalf("lost the stable error class: %v", wrapped)
		}
		if got := peerFailureStatus(wrapped); got != test.want || !canRetryPeerRoute(got) {
			t.Errorf("retry status for %v = %q; want %q", test.err, got, test.want)
		}
		if peerConnectionFailed(wrapped) != test.dial {
			t.Errorf("dial classification for %v should be %v", test.err, test.dial)
		}
	}
	if canRetryPeerRoute(incompatibleState) || peerFailureStatus(ErrInvalidResponse) != incompatibleState {
		t.Fatal("invalid history should not be treated as network route loss")
	}
	if peerConnectionFailed(peerDialError(&net.OpError{Op: "read", Err: context.DeadlineExceeded})) ||
		peerConnectionFailed(peerDialError(context.DeadlineExceeded)) {
		t.Fatal("a request timeout without a known dial failure must leave other datasets eligible")
	}
}

func TestPairedSyncSkipsOtherDatasetsOnlyAfterFailedDial(t *testing.T) {
	var contactRequests, followupRequests atomic.Int64
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A reachable older peer can reject chat or history and still answer other datasets.
		switch r.URL.Path {
		case contactsPath:
			contactRequests.Add(1)
			http.NotFound(w, r)
		case followupsPath:
			followupRequests.Add(1)
			http.NotFound(w, r)
		default:
			http.Error(w, "fixture dataset unavailable", http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(server.Close)
	cert, seed, err := newIdentity()
	if err != nil {
		t.Fatal(err)
	}
	identity, err := parseIdentity(cert, seed)
	if err != nil {
		t.Fatal(err)
	}
	reachable := netip.MustParseAddrPort(server.Listener.Addr().String())
	unreachable := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.2"), reachable.Port())
	record := peerRecord{ID: fingerprint(server.Certificate()), Name: "Fixture peer", Address: unreachable.String(), Purpose: purposeBoth}
	var cursorReads, contactsChecks int
	node := &Node[string]{
		ctx: t.Context(), identity: identity, allowLoopback: true, peers: make(map[string]*peerState),
		opts: Options[string]{
			Chat: (&chatFixture{}).options(),
			Cursor: func(context.Context, string) (int64, error) {
				cursorReads++
				return 0, nil
			},
			Contacts: &ContactOptions{Enabled: func(context.Context, string, string) (bool, error) {
				contactsChecks++
				return true, nil
			}},
			Followups: &FollowupOptions{Request: func(context.Context, string, string) (followupsync.Request, error) {
				return followupsync.Request{Version: 1, Coordinator: record.ID}, nil
			}},
		},
	}
	peer := node.newPeer(record)
	t.Cleanup(peer.cancel)
	node.peers[record.ID] = peer
	node.pull(record.ID, false)
	if peer.status.Connected || !canRetryPeerRoute(peer.status.Error) || peer.status.ContactStatus != "unavailable" ||
		peer.status.FollowupStatus != "unavailable" || cursorReads != 0 || contactsChecks != 0 {
		t.Fatalf("failed dial repeated dataset work: %+v, history=%d, contacts=%d", peer.status, cursorReads, contactsChecks)
	}

	peer.peerRecord.Address = reachable.String()
	node.pull(record.ID, true)
	if peer.status.Error != incompatibleState || peer.status.ContactStatus != "waiting" || peer.status.FollowupStatus != "waiting" ||
		cursorReads != 1 || contactsChecks != 1 || contactRequests.Load() != 1 || followupRequests.Load() != 1 {
		t.Fatalf("reachable peer did not check independent datasets: %+v, history=%d, contacts=%d, requests=%d/%d",
			peer.status, cursorReads, contactsChecks, contactRequests.Load(), followupRequests.Load())
	}
}

func TestPairedHistoryProgressShowsEmptyBackfillThenAcknowledgedTransfer(t *testing.T) {
	desktopHistory, phoneHistory := testHistory(), testHistory()
	desktopHistory.progress = "preparing"
	desktop, phone := desktopHistory.open(t), phoneHistory.open(t)
	desktopInvite, _ := pairedFixtures(t, desktop, phone)
	await(t, func() bool {
		phoneView, desktopView := phone.Status().Peers[0], desktop.Status().Peers[0]
		return phoneView.Connected && phoneView.LastSync > 0 && phoneView.ReceivingHistory == "preparing" &&
			desktopView.SendingHistory == "preparing" && desktopView.ReceivingHistory == "unknown"
	})
	if phoneHistory.count(desktopInvite.Fingerprint) != 0 {
		t.Fatal("empty preparation page projected data")
	}
	// A reciprocal startup check can acknowledge the final page immediately after
	// commit. Hold that commit so the test sees the unacknowledged phase directly.
	commit := make(chan struct{})
	beforeCommit := func(ctx context.Context, batch Batch[string]) error {
		if len(batch.Changes) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-commit:
			return nil
		}
	}
	phoneHistory.beforeApply.Store(&beforeCommit)
	desktopHistory.mu.Lock()
	desktopHistory.source = []string{"one eligible change"}
	desktopHistory.progress = "caught_up"
	desktopHistory.mu.Unlock()
	if err := phone.Sync(desktopInvite.Fingerprint); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool {
		return desktop.Status().Peers[0].SendingHistory == "transferring" &&
			phoneHistory.count(desktopInvite.Fingerprint) == 0
	})
	close(commit)
	await(t, func() bool {
		return phone.Status().Peers[0].ReceivingHistory == "caught_up" && phoneHistory.count(desktopInvite.Fingerprint) == 1
	})
	if err := phone.Sync(desktopInvite.Fingerprint); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool { return desktop.Status().Peers[0].SendingHistory == "caught_up" })
}

func TestInvitePinTamperingAndUnpairedReads(t *testing.T) {
	host := testHistory("private history").open(t)
	other := testHistory().open(t)
	invite, err := host.Invite("Test Desktop", testAddress)
	if err != nil {
		t.Fatal(err)
	}
	tampered := "A" + invite.Invite[1:]
	if _, err := other.Preview(tampered); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("tampered invitation accepted: %v", err)
	}
	preview, err := other.Preview(invite.Invite)
	if err != nil {
		t.Fatal(err)
	}
	cert, seed, err := newIdentity()
	if err != nil {
		t.Fatal(err)
	}
	identity, err := parseIdentity(cert, seed)
	if err != nil {
		t.Fatal(err)
	}
	var batch Batch[string]
	record := peerRecord{ID: preview.Fingerprint, Name: "Test Desktop", Address: preview.Address}
	if err := other.peerCall(t.Context(), identity, record, historyPath, historyQuery{}, &batch, maxBatchBytes); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("unpaired client received history: %v", err)
	}
	record.ID = fingerprint(identity.Leaf)
	var paired pairResponse
	if err := other.peerCall(t.Context(), identity, record, pairPath, pairRequest{}, &paired, 4096); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("unexpected server pin was accepted: %v", err)
	}
	if err := other.peerCall(t.Context(), tls.Certificate{}, record, historyPath, historyQuery{}, &batch, maxBatchBytes); err == nil {
		t.Fatal("client without certificate received history")
	}
}

func TestInviteSerializesConsumptionAndKeepsTrustWhenSaveFails(t *testing.T) {
	store := testHistory()
	host, first, second := store.open(t), testHistory().open(t), testHistory().open(t)
	invite, err := host.Invite("Test Desktop", testAddress)
	if err != nil {
		t.Fatal(err)
	}
	store.failSave.Store(true)
	if _, err := first.Pair(t.Context(), "Test Phone", invite.Invite, testAddress); err == nil {
		t.Fatal("pair succeeded without persisted trust")
	}
	if s := host.Status(); len(s.Peers) != 0 || !s.InviteActive {
		t.Fatalf("failed save changed trust or invite: %+v", s)
	}
	store.failSave.Store(false)
	results := make(chan error, 2)
	for _, node := range []*Node[string]{first, second} {
		go func() {
			_, err := node.Pair(t.Context(), "Test Phone", invite.Invite, testAddress)
			results <- err
		}()
	}
	errA, errB := <-results, <-results
	if (errA == nil) == (errB == nil) || len(host.Status().Peers) != 1 {
		t.Fatalf("one invitation must pair exactly one peer: %v / %v", errA, errB)
	}
	if _, err := testHistory().open(t).Pair(t.Context(), "Test Replay", invite.Invite, testAddress); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("replay result = %v", err)
	}
}

func TestUnpairCancelsInFlightAndPreservesHistory(t *testing.T) {
	desktopState, phoneState := testHistory("existing desktop"), testHistory("existing phone")
	desktop, phone := desktopState.open(t), phoneState.open(t)
	desktopPreview, phonePeer := pairedFixtures(t, desktop, phone)
	await(t, func() bool { return phoneState.count(desktopPreview.Fingerprint) == 1 })
	desktopState.add("new desktop")
	started, cancelled := make(chan struct{}), make(chan struct{})
	var startOnce, stopOnce sync.Once
	block := func(ctx context.Context) error {
		startOnce.Do(func() { close(started) })
		<-ctx.Done()
		stopOnce.Do(func() { close(cancelled) })
		return ctx.Err()
	}
	desktopState.block.Store(&block)
	if err := phone.Sync(desktopPreview.Fingerprint); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("manual history fetch did not reach desktop")
	}
	if err := desktop.Unpair(phonePeer.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-cancelled:
	default:
		t.Fatal("unpair returned before the admitted export was cancelled")
	}
	if len(desktop.Status().Peers) != 0 || phoneState.count(desktopPreview.Fingerprint) != 1 {
		t.Fatal("unpair failed to revoke trust or changed retained history")
	}
	if err := desktop.Sync(phonePeer.ID); !errors.Is(err, ErrPeerNotFound) {
		t.Fatalf("revoked history request was admitted: %v", err)
	}
	if conn, err := net.DialTimeout("tcp", desktopPreview.Address, time.Second); err == nil {
		_ = conn.Close()
		t.Fatal("unpair left the last idle listener running")
	}
}

func TestCanceledAndPausedInvitations(t *testing.T) {
	hostHistory := testHistory()
	host, client := hostHistory.open(t), testHistory().open(t)
	first, err := host.Invite("Test Desktop", testAddress)
	if err != nil {
		t.Fatal(err)
	}
	second, err := host.Invite("Test Desktop", testAddress)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Pair(t.Context(), "Test Phone", first.Invite, testAddress); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("superseded invite returned %v", err)
	}
	hostHistory.allowed.Store(false)
	if _, err := client.Pair(t.Context(), "Test Phone", second.Invite, testAddress); err == nil {
		t.Fatal("paused host admitted pairing")
	}
	host.CancelInvite()
	if host.Status().InviteActive || len(host.Status().Peers) != 0 {
		t.Fatal("canceled invite left a trusted or pending device")
	}
}
