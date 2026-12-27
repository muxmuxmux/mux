// Package devicesync pairs Mux instances and exchanges bounded read-only history over a private link.
package devicesync

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxPeers          = 8
	pollInterval      = time.Minute
	maxBatchRecords   = 64
	maxBatchBytes     = 4 << 20
	maxBatchesPerRun  = 8
	maxRequests       = 8
	requestTimeout    = 7 * time.Second
	syncTimeout       = 20 * time.Second
	peerDisconnected  = "peer_unavailable"
	incompatibleState = "history_unavailable"
)

var (
	ErrUnavailable     = errors.New("Device Sync is unavailable")
	ErrPaused          = errors.New("Device Sync is paused in Incognito")
	ErrInvalidInvite   = errors.New("the Device Sync invitation is invalid or expired")
	ErrInvalidAddress  = errors.New("choose an available private address for this device")
	ErrInvalidName     = errors.New("enter a valid device name")
	ErrUntrusted       = errors.New("the paired device identity could not be verified")
	ErrPeerNotFound    = errors.New("this device is no longer paired")
	ErrPeerLimit       = errors.New("the Device Sync pairing limit was reached")
	ErrBusy            = errors.New("another pairing request is in progress")
	ErrInvalidResponse = errors.New("the paired device returned an invalid history response")
)

// Batch carries one page of the sender's own projection. The store owns record validation and
// commits the next cursor atomically with the page.
type Batch[T any] struct {
	Generation string `json:"generation"`
	After      int64  `json:"after"`
	Cursor     int64  `json:"cursor"`
	More       bool   `json:"more"`
	Changes    []T    `json:"changes"`
	Progress   string `json:"-"`
}

type Options[T any] struct {
	// Load and Save use the host's private, authenticated secret store.
	Load              func() ([]byte, error)
	Save              func([]byte) error
	Allow             func() bool
	Export            func(context.Context, int64, int) (Batch[T], error)
	Cursor            func(context.Context, string) (int64, error)
	Apply             func(context.Context, string, Batch[T]) error
	State             func(context.Context, string, string, bool) error
	Change            func()
	Batch             func(string)
	Chat              *ChatOptions
	Contacts          *ContactOptions
	ChatPins          *ChatPinOptions
	LiveText          *LiveTextOptions[T]
	Followups         *FollowupOptions
	AnalyzerOwnership *AnalyzerOwnershipOptions
	AccountHistory    func(context.Context, string, string, AccountHistoryQuery) (Batch[T], error)
	// OwnDeviceChats receives certificate pins from committed combined pairing grants.
	// It runs under the node lock and must only update in-memory state.
	OwnDeviceChats func([]string)
	LANRendezvous  bool
}

type Peer struct {
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	Address              string `json:"address"`
	Purpose              string `json:"purpose,omitempty"`
	Connected            bool   `json:"connected"`
	LastSync             int64  `json:"last_sync,omitempty"`
	Error                string `json:"error,omitempty"`
	ReceivingHistory     string `json:"receiving_history,omitempty"`
	SendingHistory       string `json:"sending_history,omitempty"`
	ChatPending          int    `json:"chat_pending,omitempty"`
	ChatSending          bool   `json:"chat_sending,omitempty"`
	ChatError            string `json:"chat_error,omitempty"`
	ContactStatus        string `json:"contact_status,omitempty"`
	ContactPending       int    `json:"contact_pending,omitempty"`
	FollowupStatus       string `json:"followup_status,omitempty"`
	FollowupCoordinator  string `json:"followup_coordinator,omitempty"`
	BackgroundProcessing string `json:"background_processing,omitempty"`
	ChatPinStatus        string `json:"chat_pin_status,omitempty"`
}

func (p Peer) IsOwnDevice() bool { return p.Purpose == purposeBoth }

type Status struct {
	Enabled      bool   `json:"enabled"`
	InviteActive bool   `json:"invite_active"`
	Listener     string `json:"listener,omitempty"`
	Address      string `json:"address,omitempty"`
	Peers        []Peer `json:"peers"`
}

type peerRecord struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Purpose string `json:"purpose,omitempty"`
}

type savedState struct {
	Version int          `json:"version"`
	Cert    []byte       `json:"cert"`
	Seed    []byte       `json:"seed"`
	Port    uint16       `json:"port"`
	Peers   []peerRecord `json:"peers"`
}

type peerState struct {
	peerRecord
	ctx             context.Context
	cancel          context.CancelFunc
	active          sync.WaitGroup
	acceptedHistory bool
	observed        observedPeerAddress
	retry           peerRetry
	// attachmentRetry is the wait of the queued attachment attachmentID after failed uploads.
	attachmentRetry peerRetry
	attachmentID    string
	chatSending     bool
	chatPinSupport  bool
	liveTextReady   bool
	liveTextRetry   time.Time
	liveTexts       []LiveTextRef
	status          Peer
}

type Node[T any] struct {
	opts          Options[T]
	ctx           context.Context
	cancel        context.CancelFunc
	mu            sync.Mutex
	wg            sync.WaitGroup
	closed        bool
	saved         savedState
	identity      tls.Certificate
	address       netip.Addr
	peers         map[string]*peerState
	invite        *inviteData
	server        *http.Server
	pairing       bool
	pairingID     string
	pairingCancel context.CancelFunc
	revoking      map[string]bool
	queued        map[string]bool
	wake          chan struct{}
	liveTextWake  chan struct{}
	chatSlots     chan struct{}
	allowLoopback bool
	rendezvous    rendezvousState
}

func New[T any](ctx context.Context, opts Options[T]) (*Node[T], error) {
	return newNode(ctx, opts, false)
}

func newNode[T any](parent context.Context, opts Options[T], allowLoopback bool) (*Node[T], error) {
	if opts.Load == nil || opts.Save == nil || opts.Export == nil || opts.Cursor == nil || opts.Apply == nil {
		return nil, ErrUnavailable
	}
	if opts.Chat != nil && (opts.Chat.Next == nil || opts.Chat.Receive == nil || opts.Chat.Acknowledge == nil) {
		return nil, ErrUnavailable
	}
	if c := opts.Contacts; c != nil && (c.Enabled == nil || c.Enable == nil || c.Remove == nil || c.Export == nil || c.Apply == nil || c.Change == nil) {
		return nil, ErrUnavailable
	}
	if pins := opts.ChatPins; pins != nil && (pins.Export == nil || pins.Apply == nil || pins.Remove == nil || pins.Change == nil) {
		return nil, ErrUnavailable
	}
	if f := opts.Followups; f != nil && (f.Request == nil || f.Set == nil || f.Export == nil || f.Apply == nil) {
		return nil, ErrUnavailable
	}
	if f := opts.Followups; f != nil && f.Defaults != nil && (f.Defaults.State == nil || f.Defaults.Enable == nil || f.Defaults.NativeReady == nil) {
		return nil, ErrUnavailable
	}
	if opts.AnalyzerOwnership != nil && opts.AnalyzerOwnership.Handle == nil {
		return nil, ErrUnavailable
	}
	raw, err := opts.Load()
	if err != nil {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithCancel(parent)
	n := &Node[T]{
		opts: opts, ctx: ctx, cancel: cancel, allowLoopback: allowLoopback,
		saved: savedState{Version: protocolVersion}, peers: make(map[string]*peerState),
		queued: make(map[string]bool), revoking: make(map[string]bool), wake: make(chan struct{}, 1),
		chatSlots: make(chan struct{}, 1),
	}
	if len(raw) != 0 {
		if err := n.load(raw); err != nil {
			cancel()
			return nil, err
		}
	}
	if opts.LiveText != nil && opts.LiveText.Export != nil {
		n.liveTextWake = make(chan struct{}, 1)
		n.wg.Add(1)
		go n.runLiveText()
	}
	n.reportOwnDeviceChats()
	n.wg.Add(1)
	go n.run()
	return n, nil
}

func (n *Node[T]) load(raw []byte) error {
	saved, identity, err := validateSavedState(raw, n.opts.Chat != nil, n.allowLoopback)
	if err != nil {
		return err
	}
	n.saved, n.identity = saved, identity
	for _, record := range saved.Peers {
		n.peers[record.ID] = n.newPeer(record)
	}
	return nil
}

func validateSavedState(raw []byte, chat, allowLoopback bool) (savedState, tls.Certificate, error) {
	var saved savedState
	if err := json.Unmarshal(raw, &saved); err != nil ||
		(saved.Version != protocolVersion && saved.Version != scopedStateVersion) ||
		saved.Port == 0 || len(saved.Peers) > maxPeers {
		return savedState{}, tls.Certificate{}, ErrUnavailable
	}
	identity, err := parseIdentity(saved.Cert, saved.Seed)
	if err != nil {
		return savedState{}, tls.Certificate{}, ErrUnavailable
	}
	seen := map[string]bool{}
	for _, record := range saved.Peers {
		validScope := record.Purpose == "" || saved.Version == scopedStateVersion && chat && validPurpose(record.Purpose)
		if !validFingerprint(record.ID) || record.ID == fingerprint(identity.Leaf) ||
			!validScope || !validName(record.Name) || !validEndpoint(record.Address, allowLoopback) || seen[record.ID] {
			return savedState{}, tls.Certificate{}, ErrUnavailable
		}
		seen[record.ID] = true
	}
	return saved, identity, nil
}

// VerifiedOwnDeviceChatPins reads combined trust from the same private state and validation used
// by New. Startup grouping uses it before starting the transport or any peer requests.
func VerifiedOwnDeviceChatPins(raw []byte) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	saved, _, err := validateSavedState(raw, true, false)
	if err != nil {
		return nil, err
	}
	return ownDeviceChatPins(saved.Peers), nil
}

func (n *Node[T]) Status() Status {
	n.mu.Lock()
	defer n.mu.Unlock()
	status := Status{Enabled: !n.closed, Peers: make([]Peer, 0, len(n.peers)),
		InviteActive: n.invite != nil && n.invite.Expires > time.Now().Unix()}
	switch {
	case n.server != nil:
		status.Listener = "listening"
	case len(n.peers) != 0:
		status.Listener = "unavailable"
	default:
		status.Listener = "idle"
	}
	if n.address.IsValid() && n.server != nil {
		status.Address = netip.AddrPortFrom(n.address, n.saved.Port).String()
	}
	for _, peer := range n.peers {
		view := peer.status
		view.ChatSending = peer.chatSending
		status.Peers = append(status.Peers, view)
	}
	sort.Slice(status.Peers, func(i, j int) bool { return status.Peers[i].ID < status.Peers[j].ID })
	return status
}

func (n *Node[T]) Invite(name, address string) (Invitation, error) {
	return n.InviteFor(name, address, "")
}

// InviteFor creates an invitation with the requested pairing scope.
func (n *Node[T]) InviteFor(name, address, purpose string) (Invitation, error) {
	if !n.supportsPurpose(purpose) {
		return Invitation{}, ErrInvalidInvite
	}
	name = strings.TrimSpace(name)
	if !validName(name) {
		return Invitation{}, ErrInvalidName
	}
	ip, err := getLocalIP(address, "", n.allowLoopback)
	if err != nil {
		return Invitation{}, err
	}
	if !n.allowed() {
		return Invitation{}, ErrPaused
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return Invitation{}, ErrUnavailable
	}
	if len(n.peers) >= maxPeers {
		return Invitation{}, ErrPeerLimit
	}
	if err := n.listenLocked(); err != nil {
		return Invitation{}, err
	}
	n.address = ip
	data := inviteData{
		Version: protocolVersion, Purpose: purpose, Name: name, Address: netip.AddrPortFrom(ip, n.saved.Port).String(),
		Expires: time.Now().Add(inviteLifetime).Unix(), Cert: n.saved.Cert, Token: make([]byte, 32),
	}
	if _, err := rand.Read(data.Token); err != nil {
		n.stopIfUnusedLocked()
		return Invitation{}, ErrUnavailable
	}
	code, err := encodeInvite(data, n.identity.PrivateKey.(ed25519.PrivateKey))
	if err != nil {
		n.stopIfUnusedLocked()
		return Invitation{}, ErrUnavailable
	}
	n.invite = &data
	return Invitation{code, data.Expires, fingerprint(n.identity.Leaf), purpose}, nil
}

func (n *Node[T]) Preview(code string) (Preview, error) {
	_, preview, err := decodeInvite(code, n.allowLoopback)
	return preview, err
}

func (n *Node[T]) CancelInvite() {
	n.mu.Lock()
	n.invite = nil
	n.stopIfUnusedLocked()
	n.mu.Unlock()
	n.changed()
}

func (n *Node[T]) Pair(ctx context.Context, name, code, address string) (Peer, error) {
	name = strings.TrimSpace(name)
	if !validName(name) {
		return Peer{}, ErrInvalidName
	}
	invite, preview, err := decodeInvite(code, n.allowLoopback)
	if err != nil || !n.supportsPurpose(invite.Purpose) {
		return Peer{}, ErrInvalidInvite
	}
	ip, err := getLocalIP(address, invite.Address, n.allowLoopback)
	if err != nil {
		return Peer{}, err
	}
	if !n.allowed() {
		return Peer{}, ErrPaused
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	stop := context.AfterFunc(n.ctx, cancel)
	defer stop()
	identity, endpoint, err := n.beginPair(ip, preview.Fingerprint, cancel)
	if err != nil {
		return Peer{}, err
	}
	defer n.endPair()

	record := peerRecord{ID: preview.Fingerprint, Name: preview.Name, Address: preview.Address, Purpose: invite.Purpose}
	var response pairResponse
	err = n.peerCall(ctx, identity, record, pairPath, pairRequest{
		Name: name, Address: endpoint, Token: invite.Token, Purpose: invite.Purpose,
	}, &response, 4096)
	if err != nil {
		return Peer{}, err
	}
	if !response.Paired || response.Purpose != invite.Purpose || !n.allowed() {
		return Peer{}, ErrUntrusted
	}

	n.mu.Lock()
	if ctx.Err() != nil {
		n.mu.Unlock()
		return Peer{}, ErrUnavailable
	}
	peer, err := n.savePeerLocked(record)
	n.mu.Unlock()
	if err == nil {
		n.changed()
	}
	return peer, err
}

func (n *Node[T]) beginPair(ip netip.Addr, remote string, cancel context.CancelFunc) (tls.Certificate, string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return tls.Certificate{}, "", ErrUnavailable
	}
	if n.pairing || n.revoking[remote] {
		return tls.Certificate{}, "", ErrBusy
	}
	if n.peers[remote] == nil && len(n.peers) >= maxPeers {
		return tls.Certificate{}, "", ErrPeerLimit
	}
	if err := n.listenLocked(); err != nil {
		return tls.Certificate{}, "", err
	}
	if remote == fingerprint(n.identity.Leaf) {
		n.stopIfUnusedLocked()
		return tls.Certificate{}, "", ErrInvalidInvite
	}
	n.address = ip
	n.pairing = true
	n.pairingID, n.pairingCancel = remote, cancel
	n.wg.Add(1)
	return n.identity, netip.AddrPortFrom(ip, n.saved.Port).String(), nil
}

func (n *Node[T]) endPair() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.pairing = false
	n.pairingID, n.pairingCancel = "", nil
	n.stopIfUnusedLocked()
	n.wg.Done()
}

func (n *Node[T]) Sync(id string) error {
	if !n.allowed() {
		return ErrPaused
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return ErrUnavailable
	}
	peer := n.peers[id]
	if peer == nil {
		return ErrPeerNotFound
	}
	peer.retry, peer.attachmentRetry = peerRetry{}, peerRetry{}
	n.queueLocked(id, true)
	return nil
}

func (n *Node[T]) Unpair(id string) error {
	n.mu.Lock()
	peer := n.peers[id]
	if n.closed || peer == nil {
		n.mu.Unlock()
		return ErrPeerNotFound
	}
	next := n.saved
	next.Peers = make([]peerRecord, 0, len(n.saved.Peers)-1)
	for _, record := range n.saved.Peers {
		if record.ID != id {
			next.Peers = append(next.Peers, record)
		}
	}
	if err := n.saveLocked(next); err != nil {
		n.mu.Unlock()
		return err
	}
	deviceID := fingerprint(n.identity.Leaf)
	delete(n.peers, id)
	delete(n.queued, id)
	n.revoking[id] = true
	peer.cancel()
	if n.pairingID == id {
		n.pairingCancel()
	}
	n.invite = nil
	n.stopIfUnusedLocked()
	n.updateRendezvousLocked()
	n.mu.Unlock()
	// Wait for requests admitted under the old trust before reporting revocation.
	peer.active.Wait()
	if permits(peer.Purpose, "") && n.opts.State != nil {
		_ = n.opts.State(n.ctx, id, peer.Name, false)
	}
	if n.opts.Contacts != nil && peer.Purpose == purposeBoth {
		_ = n.opts.Contacts.Remove(n.ctx, id)
		n.opts.Contacts.Change()
	}
	if n.opts.ChatPins != nil && peer.Purpose == purposeBoth {
		_ = n.opts.ChatPins.Remove(n.ctx, id)
		n.opts.ChatPins.Change()
	}
	if n.opts.Followups != nil && peer.Purpose == purposeBoth {
		_ = n.opts.Followups.Set(n.ctx, deviceID, id, "", false)
	}
	n.mu.Lock()
	delete(n.revoking, id)
	n.mu.Unlock()
	n.changed()
	return nil
}

func (n *Node[T]) Close() {
	n.mu.Lock()
	if !n.closed {
		n.closed = true
		n.cancel()
		n.invite = nil
		n.stopLocked()
	}
	n.mu.Unlock()
	n.wg.Wait()
}

func (n *Node[T]) saveLocked(next savedState) error {
	data, err := json.Marshal(next)
	if err != nil || n.opts.Save(data) != nil {
		return ErrUnavailable
	}
	n.saved = next
	n.reportOwnDeviceChats()
	return nil
}

func (n *Node[T]) reportOwnDeviceChats() {
	if n.opts.OwnDeviceChats != nil {
		n.opts.OwnDeviceChats(ownDeviceChatPins(n.saved.Peers))
	}
}

func ownDeviceChatPins(records []peerRecord) []string {
	var peers []string
	for _, record := range records {
		if record.Purpose == purposeBoth {
			peers = append(peers, record.ID)
		}
	}
	return peers
}

func (n *Node[T]) newPeer(record peerRecord) *peerState {
	ctx, cancel := context.WithCancel(n.ctx)
	return &peerState{
		peerRecord: record, ctx: ctx, cancel: cancel,
		status: Peer{ID: record.ID, Name: record.Name, Address: record.Address, Purpose: record.Purpose},
	}
}

func (n *Node[T]) savePeerLocked(record peerRecord) (Peer, error) {
	if n.closed {
		return Peer{}, ErrUnavailable
	}
	if n.revoking[record.ID] {
		return Peer{}, ErrBusy
	}
	previous := n.peers[record.ID]
	if previous != nil && previous.Purpose != record.Purpose {
		// Both requests have been separately authorized by signed, one-use invitations.
		record.Purpose = purposeBoth
	}
	if previous == nil && len(n.peers) >= maxPeers {
		return Peer{}, ErrPeerLimit
	}
	if previous == nil && record.Purpose == purposeBoth && n.opts.Contacts != nil {
		if err := n.opts.Contacts.Remove(n.ctx, record.ID); err != nil {
			return Peer{}, ErrUnavailable
		}
	}
	if previous == nil && record.Purpose == purposeBoth && n.opts.ChatPins != nil {
		if err := n.opts.ChatPins.Remove(n.ctx, record.ID); err != nil {
			return Peer{}, ErrUnavailable
		}
	}
	if previous == nil && record.Purpose == purposeBoth && n.opts.Followups != nil {
		if err := n.opts.Followups.Set(n.ctx, fingerprint(n.identity.Leaf), record.ID, "", false); err != nil {
			return Peer{}, ErrUnavailable
		}
	}
	next := n.saved
	if record.Purpose != "" {
		// A build that predates scoped trust must fail closed when opening this data.
		next.Version = scopedStateVersion
	}
	next.Peers = make([]peerRecord, 0, len(n.saved.Peers)+1)
	for _, known := range n.saved.Peers {
		if known.ID != record.ID {
			next.Peers = append(next.Peers, known)
		}
	}
	next.Peers = append(next.Peers, record)
	if err := n.saveLocked(next); err != nil {
		return Peer{}, err
	}
	if previous != nil {
		// Retain one admission counter per identity while an explicit re-pair updates its address.
		if previous.Address != record.Address {
			previous.liveTextReady = false
			previous.liveTextRetry = time.Time{}
		}
		previous.peerRecord = record
		previous.status.Name = record.Name
		previous.status.Address = record.Address
		previous.status.Purpose = record.Purpose
		previous.acceptedHistory = false
		previous.observed = observedPeerAddress{}
		previous.retry, previous.attachmentRetry = peerRetry{}, peerRetry{}
		n.queueLocked(record.ID, false)
		return previous.status, nil
	}
	peer := n.newPeer(record)
	n.peers[record.ID] = peer
	n.queueLocked(record.ID, false)
	return peer.status, nil
}

func (n *Node[T]) queueLocked(id string, manual bool) {
	n.queued[id] = n.queued[id] || manual
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

func (n *Node[T]) allowed() bool {
	return n.ctx.Err() == nil && (n.opts.Allow == nil || n.opts.Allow())
}

func (n *Node[T]) changed() {
	if n.opts.Change != nil {
		n.opts.Change()
	}
}

func (n *Node[T]) run() {
	defer n.wg.Done()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	n.mu.Lock()
	if !n.closed && len(n.peers) != 0 {
		_ = n.listenLocked()
		for id := range n.peers {
			n.queueLocked(id, false)
		}
	}
	n.mu.Unlock()
	for {
		select {
		case <-n.ctx.Done():
			return
		case <-ticker.C:
			n.mu.Lock()
			expired := n.invite != nil && n.invite.Expires <= time.Now().Unix()
			if expired {
				n.invite = nil
				n.stopIfUnusedLocked()
			}
			if len(n.peers) != 0 && !n.closed {
				_ = n.listenLocked()
				n.queueDuePeersLocked(time.Now())
			}
			n.mu.Unlock()
			if expired {
				n.changed()
			}
		case <-n.wake:
			n.drain()
		}
	}
}

func (n *Node[T]) drain() {
	n.mu.Lock()
	pending := n.queued
	n.queued = make(map[string]bool)
	n.mu.Unlock()
	for id, manual := range pending {
		n.pull(id, manual)
	}
}

func (n *Node[T]) pull(id string, manual bool) {
	n.mu.Lock()
	peer := n.peers[id]
	if n.closed || peer == nil {
		n.mu.Unlock()
		return
	}
	peer.active.Add(1)
	record := peer.peerRecord
	identity := n.identity
	n.mu.Unlock()
	defer peer.active.Done()

	previousAddress := record.Address
	record, triedRecovery := n.recoverPeerAddress(peer, identity, record)
	var applied bool
	var receiving string
	var historyErr, chatErr error
	hasChat := permits(record.Purpose, PurposeMessages)
	hasHistory := permits(record.Purpose, "")
	if hasChat {
		chatErr = n.sendChat(identity, peer, record)
	}
	ctx, cancel := context.WithTimeout(peer.ctx, syncTimeout)
	defer cancel()
	if hasHistory && peerConnectionFailed(chatErr) {
		// All datasets share the peer's TCP endpoint. Only a failed dial
		// rules it out for this pass. A request or response error does not.
		historyErr = chatErr
	} else if hasHistory {
		applied, receiving, historyErr = n.pullBatches(ctx, identity, record)
	}

	if applied && n.opts.Batch != nil {
		n.opts.Batch(id)
	}
	connected := (hasHistory && historyErr == nil) || (hasChat && chatErr == nil)
	if peer.ctx.Err() != nil {
		return
	}
	if hasHistory && n.opts.State != nil {
		stateCtx, stateCancel := context.WithTimeout(peer.ctx, requestTimeout)
		if err := n.opts.State(stateCtx, record.ID, record.Name, historyErr == nil); err != nil && historyErr == nil {
			historyErr = ErrInvalidResponse
		}
		stateCancel()
	}
	routeUnavailable := peerConnectionFailed(historyErr)
	contacts := n.pullContacts(peer, identity, record, routeUnavailable)
	followups := n.pullFollowups(peer, identity, record, routeUnavailable)
	chatPins := n.pullChatPins(peer, identity, record, historyErr)
	if opts := n.opts.AnalyzerOwnership; opts != nil && opts.Observe != nil &&
		historyErr == nil && chatErr == nil && record.Purpose == purposeBoth {
		opts.Observe(peer.ctx, id)
	}

	n.mu.Lock()
	if n.peers[id] != peer || n.closed || peer.peerRecord != record {
		n.mu.Unlock()
		return
	}
	updated := peer.status
	if routeUnavailable {
		peer.liveTextReady = false
	}
	updated.Connected = connected
	updated.ReceivingHistory = receiving
	updated.ChatError = chatPeerFailureStatus(chatErr)
	updated.ContactStatus = contacts
	updated.FollowupStatus = followups
	updated.ChatPinStatus = chatPins
	if connected {
		updated.LastSync = time.Now().Unix()
	}
	// The main dataset error describes the history grant whenever it exists.
	// A failed direct message has its own result while the link is reachable.
	err := historyErr
	if !hasHistory {
		err = chatErr
	}
	switch {
	case err == nil:
		updated.Error = ""
	case errors.Is(err, ErrPaused):
		updated.Error = "paused"
	default:
		updated.Error = peerFailureStatus(err)
	}
	if !connected && peerConnectionFailed(err) {
		peer.retry.failed(time.Now())
	} else {
		peer.retry = peerRetry{}
	}
	changed := applied || manual || previousAddress != record.Address || updated.Connected != peer.status.Connected ||
		updated.Error != peer.status.Error || updated.ReceivingHistory != peer.status.ReceivingHistory ||
		updated.ChatError != peer.status.ChatError || updated.ContactStatus != peer.status.ContactStatus ||
		updated.FollowupStatus != peer.status.FollowupStatus ||
		updated.ChatPinStatus != peer.status.ChatPinStatus
	peer.status = updated
	n.updateRendezvousLocked()
	if !connected && err != nil && canRetryPeerRoute(updated.Error) && !triedRecovery && peer.observed.fresh() {
		n.queueLocked(id, false)
	}
	n.mu.Unlock()
	if changed {
		n.changed()
	}
}

func (n *Node[T]) pullBatches(ctx context.Context, identity tls.Certificate, peer peerRecord) (bool, string, error) {
	if !n.allowed() {
		return false, "", ErrPaused
	}
	cursor, err := n.opts.Cursor(ctx, peer.ID)
	if err != nil || cursor < 0 {
		return false, "", ErrInvalidResponse
	}
	applied := false
	progress := "unknown"
	for range maxBatchesPerRun {
		var batch Batch[T]
		if err := n.peerCall(ctx, identity, peer, historyPath, historyQuery{After: cursor}, &batch, maxBatchBytes); err != nil {
			return applied, "", err
		}
		if !validBatch(batch, cursor) {
			return applied, "", ErrInvalidResponse
		}
		if !n.allowed() || ctx.Err() != nil {
			return applied, "", ErrPaused
		}
		if err := n.opts.Apply(ctx, peer.ID, batch); err != nil {
			return applied, "", ErrInvalidResponse
		}
		applied = applied || len(batch.Changes) != 0
		progress = historyProgress(batch)
		cursor = batch.Cursor
		if !batch.More {
			break
		}
	}
	return applied, progress, nil
}

func historyProgress[T any](batch Batch[T]) string {
	switch {
	case batch.Progress == "preparing":
		return "preparing"
	case batch.Progress == "transferring" && batch.More:
		return "transferring"
	case batch.Progress == "caught_up" && !batch.More:
		return "caught_up"
	default:
		return "unknown"
	}
}

func validBatch[T any](batch Batch[T], after int64) bool {
	return batch.Generation != "" && len(batch.Generation) <= 128 &&
		batch.After == after && batch.Cursor >= after &&
		len(batch.Changes) <= maxBatchRecords &&
		(!batch.More || batch.Cursor > after) && (len(batch.Changes) == 0 || batch.Cursor > after)
}
