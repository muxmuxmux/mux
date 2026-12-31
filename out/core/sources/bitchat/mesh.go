package bitchat

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// PeerInfo is what the node knows about a peer from its verified announcements.
type PeerInfo struct {
	ID          PeerID
	Nickname    string
	Fingerprint string // hex SHA-256 of the Noise static key; empty until known
	Direct      bool   // heard directly on a link, not relayed
	Unnamed     bool   // no announcement heard yet: Nickname is a placeholder
	LastSeen    time.Time
}

// Events receives what the mesh hears. Every call comes from the node's own goroutine, so an
// implementation must not call the node's synchronous methods from inside it.
type Events interface {
	// PeerSeen reports a verified announcement (a new peer, a returning one, or a new nickname).
	PeerSeen(p PeerInfo)
	// PublicMessage is a message on the public mesh chat.
	PublicMessage(from PeerInfo, id, text string, ts time.Time)
	// PrivateMessage is a decrypted private message addressed to this node. An error means it was not
	// kept: the sender then gets no delivery receipt and sends it again.
	PrivateMessage(from PeerInfo, id, text string, ts time.Time) error
	// MessageStatus moves one of the user's private messages to sent, delivered, read or failed.
	MessageStatus(id, status, errMsg string)
	// NearbyChanged reports how many peers are in range.
	NearbyChanged(n int)
}

// Options configure a Node.
type Options struct {
	Identity *Identity
	Nickname string
	// Send writes one frame to a link. It must not block for long.
	Send   func(link string, frame []byte)
	Events Events
	Log    zerolog.Logger

	Now  func() time.Time
	Rand io.Reader
	// Relay jitter for broadcast packets; zero means 10–220 ms.
	JitterMin, JitterMax time.Duration
	// Announce interval while linked; zero means 15–30 s.
	AnnounceMin, AnnounceMax time.Duration
}

// Mesh limits and timings (bitchat.md "Protocol").
const (
	maxFrameDefault    = 512
	denseDegree        = 6
	denseTTL           = 5
	reachableFor       = 60 * time.Second
	handshakeTimeout   = 10 * time.Second
	handshakeRetryMin  = 15 * time.Second
	handshakeRetryMax  = 10 * time.Minute
	outboxPerPeer      = 100
	outboxTTL          = 24 * time.Hour
	outboxMaxAttempts  = 8
	ackTimeout         = 30 * time.Second
	maxEarly           = 16
	recentPrivateIDs   = 1000
	maxPeers           = 1000
	sweepEvery         = 10 * time.Second
	sweepIdleMax       = 15 * time.Minute
	minAnnounceSpacing = time.Second
	fragmentHeader     = V1HeaderSize + IDSize + IDSize + 13
)

type link struct {
	id       string
	maxFrame int
	peer     *PeerID // bound by a direct, verified announcement
}

type peer struct {
	info       PeerInfo
	noiseKey   []byte
	signingKey []byte
	lastSeen   time.Time
	link       string
	present    bool
}

type outMsg struct {
	id       string
	text     string
	created  time.Time
	attempts int
	lastSent time.Time
	permit   func() (bool, error)
}

// handshakeRetry spaces the handshakes a peer in range does not answer.
type handshakeRetry struct {
	wait time.Duration
	next time.Time
}

type pendingRelay struct {
	timer   *time.Timer
	targets map[string]bool
}

// Node is one Bitchat mesh peer. All its state lives on one goroutine; the exported methods post
// work to it.
type Node struct {
	opts Options
	me   PeerID

	work chan func()
	quit chan struct{}
	done chan struct{}
	once sync.Once

	links    map[string]*link
	peers    map[PeerID]*peer
	sessions map[PeerID]*session
	pending  map[PeerID][][]byte  // typed private payloads waiting for a session
	early    map[PeerID][]*Packet // encrypted packets that overtook the last handshake message
	outbox   map[PeerID][]*outMsg
	retries  map[PeerID]handshakeRetry // handshakes started and not finished
	seen     *seenSet
	relays   map[string]*pendingRelay
	reasm    *reassembler
	gotIDs   map[string]bool
	gotOrder []string
	nearby   int
	lastAnn  time.Time
	annTimer *time.Timer
	sweeper  *time.Timer // nil while nothing needs a sweep
	sweepAt  time.Time
	nickname string
	stopped  bool
	lastTS   uint64
}

// NewNode creates a node; Start runs it.
func NewNode(opts Options) *Node {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Rand == nil {
		opts.Rand = rand.Reader
	}
	if opts.JitterMax == 0 {
		opts.JitterMin, opts.JitterMax = 10*time.Millisecond, 220*time.Millisecond
	}
	if opts.AnnounceMax == 0 {
		opts.AnnounceMin, opts.AnnounceMax = 15*time.Second, 30*time.Second
	}
	return &Node{opts: opts, me: opts.Identity.PeerID(), nickname: opts.Nickname,
		work: make(chan func(), 256), quit: make(chan struct{}), done: make(chan struct{}),
		links: map[string]*link{}, peers: map[PeerID]*peer{}, sessions: map[PeerID]*session{},
		pending: map[PeerID][][]byte{}, early: map[PeerID][]*Packet{}, outbox: map[PeerID][]*outMsg{},
		retries: map[PeerID]handshakeRetry{}, seen: newSeenSet(),
		relays: map[string]*pendingRelay{}, reasm: newReassembler(), gotIDs: map[string]bool{}}
}

// ID is this node's peer ID.
func (n *Node) ID() PeerID { return n.me }

// Start runs the node's loop.
func (n *Node) Start() {
	go n.loop()
}

func (n *Node) loop() {
	defer close(n.done)
	for {
		var sweep <-chan time.Time
		if n.sweeper != nil {
			sweep = n.sweeper.C
		}
		select {
		case f := <-n.work:
			f()
		case <-sweep:
			n.sweeper = nil
			n.sweep()
		case <-n.quit:
			return
		}
		n.armSweep()
	}
}

// armSweep sets the timer for the next sweep, unless one as early is set already.
func (n *Node) armSweep() {
	d := n.nextSweep()
	if d == 0 {
		return
	}
	at := time.Now().Add(d)
	if n.sweeper != nil {
		if !at.Before(n.sweepAt) {
			return
		}
		n.sweeper.Stop()
	}
	n.sweeper, n.sweepAt = time.NewTimer(d), at
}

// nextSweep is how long until the node needs a sweep; 0 is not at all (bitchat.md "Battery"). With
// no link and nobody in range, only the age of waiting messages is left to check.
func (n *Node) nextSweep() time.Duration {
	if n.stopped {
		return 0
	}
	if len(n.links) > 0 || n.nearby > 0 || len(n.reasm.m) > 0 {
		return sweepEvery
	}
	for _, s := range n.sessions {
		if !s.established() {
			return sweepEvery
		}
	}
	var next time.Duration
	now := n.opts.Now()
	for _, box := range n.outbox {
		for _, m := range box {
			if d := min(max(outboxTTL-now.Sub(m.created), sweepEvery), sweepIdleMax); next == 0 || d < next {
				next = d
			}
		}
	}
	return next
}

// do posts work to the node's goroutine; work posted after Stop is dropped.
func (n *Node) do(f func()) {
	select {
	case n.work <- f:
	case <-n.quit:
	}
}

// call runs f on the node's goroutine and waits for it.
func (n *Node) call(f func()) bool {
	ch := make(chan struct{})
	select {
	case n.work <- func() { f(); close(ch) }:
	case <-n.quit:
		return false
	}
	select {
	case <-ch:
		return true
	case <-n.done:
		return false
	}
}

// after runs f on the node's goroutine after d.
func (n *Node) after(d time.Duration, f func()) *time.Timer {
	return time.AfterFunc(d, func() { n.do(f) })
}

// Stop sends a signed leave to every link and stops the node.
func (n *Node) Stop() {
	n.once.Do(func() {
		n.call(func() {
			if len(n.links) > 0 {
				n.originate(&Packet{Type: TypeLeave}, true)
			}
			n.stopped = true
			for _, r := range n.relays {
				r.timer.Stop()
			}
			if n.annTimer != nil {
				n.annTimer.Stop()
			}
		})
		close(n.quit)
		<-n.done
		if n.sweeper != nil {
			n.sweeper.Stop()
		}
	})
}

// ---- links ----

// LinkUp registers a link that can carry frames of up to maxFrame bytes (0 means 512).
func (n *Node) LinkUp(id string, maxFrame int) {
	n.do(func() {
		if maxFrame <= 0 || maxFrame > maxFrameDefault {
			maxFrame = maxFrameDefault
		}
		n.links[id] = &link{id: id, maxFrame: maxFrame}
		// A new link hears who we are right away.
		n.scheduleAnnounce(time.Duration(100+n.randN(400)) * time.Millisecond)
	})
}

// LinkDown forgets a link.
func (n *Node) LinkDown(id string) {
	n.do(func() {
		l := n.links[id]
		delete(n.links, id)
		if l != nil && l.peer != nil {
			if p := n.peers[*l.peer]; p != nil && p.link == id {
				p.link = ""
				p.info.Direct = false
			}
		}
		n.updateNearby()
	})
}

// Receive handles one frame that arrived on a link.
func (n *Node) Receive(linkID string, frame []byte) {
	frame = append([]byte(nil), frame...)
	n.do(func() { n.receive(linkID, frame) })
}

// ---- user actions ----

// SetNickname changes the announced nickname and announces it.
func (n *Node) SetNickname(nick string) {
	n.do(func() {
		n.nickname = nick
		n.scheduleAnnounce(max(0, minAnnounceSpacing-n.opts.Now().Sub(n.lastAnn)))
	})
}

// SendPublic broadcasts a signed public message and returns its ID.
func (n *Node) SendPublic(text string) (string, error) {
	var id string
	var err error
	if !n.call(func() {
		p := &Packet{Type: TypeMessage, Payload: []byte(text)}
		if err = n.originate(p, true); err == nil {
			id = publicID(p)
			n.seen.check(packetKey(p), n.nowMS())
		}
	}) {
		return "", fmt.Errorf("bitchat is not running")
	}
	return id, err
}

// SendPrivate queues a private message (at most MaxPrivateContent bytes) to a peer and sends it as
// soon as a session allows.
func (n *Node) SendPrivate(to PeerID, id, text string) {
	n.RestoreOutbox(to, id, text, time.Time{}, 0)
}

// RestoreOutbox puts a not yet delivered private message back in the outbox, as after a restart.
func (n *Node) RestoreOutbox(to PeerID, id, text string, created time.Time, attempts int) {
	n.RestoreCheckedOutbox(to, id, text, created, attempts, nil)
}

// RestoreCheckedOutbox rechecks a queued message's local route before each transmission.
// An error defers the message. A rejected route ends the attempt.
func (n *Node) RestoreCheckedOutbox(to PeerID, id, text string, created time.Time, attempts int, permit func() (bool, error)) {
	n.do(func() {
		if created.IsZero() {
			created = n.opts.Now()
		}
		box := n.outbox[to]
		for _, m := range box {
			if m.id == id {
				return
			}
		}
		if len(box) >= outboxPerPeer {
			n.opts.Events.MessageStatus(box[0].id, "failed", "Too many undelivered messages to this peer")
			box = box[1:]
		}
		n.outbox[to] = append(box, &outMsg{id: id, text: text, created: created, attempts: attempts, permit: permit})
		n.flushOutbox(to, newOnly)
	})
}

// SendReadReceipts tells a peer its messages were read.
func (n *Node) SendReadReceipts(to PeerID, ids []string) {
	n.do(func() {
		for _, id := range ids {
			n.sendPrivatePayload(to, append([]byte{NoiseReadReceipt}, id...))
		}
	})
}

// Peers lists the peers in range.
func (n *Node) Peers() []PeerInfo {
	var out []PeerInfo
	n.call(func() {
		for _, p := range n.peers {
			if p.present {
				info := p.info
				info.LastSeen = p.lastSeen
				out = append(out, info)
			}
		}
	})
	return out
}

// Nearby is how many peers are in range.
func (n *Node) Nearby() int {
	c := 0
	n.call(func() { c = n.nearby })
	return c
}

// LinkCount is how many links are up.
func (n *Node) LinkCount() int {
	c := 0
	n.call(func() { c = len(n.links) })
	return c
}

// ---- sending ----

func (n *Node) nowMS() int64 { return n.opts.Now().UnixMilli() }

func (n *Node) randN(max int) int {
	if max <= 0 {
		return 0
	}
	var b [4]byte
	_, _ = io.ReadFull(n.opts.Rand, b[:])
	return int(binary.BigEndian.Uint32(b[:]) % uint32(max))
}

func (n *Node) jitter(lo, hi time.Duration) time.Duration {
	if hi <= lo {
		return lo
	}
	return lo + time.Duration(n.randN(int(hi-lo)))
}

// originate fills in a new packet from this node, signs it if asked, and sends it on every link.
func (n *Node) originate(p *Packet, sign bool) error {
	if p.Version == 0 {
		p.Version = 1
	}
	// Timestamps only move forward, so a receiver orders pieces sent in the same millisecond.
	ts := uint64(n.nowMS())
	if ts <= n.lastTS {
		ts = n.lastTS + 1
	}
	n.lastTS = ts
	p.TTL, p.Timestamp, p.Sender = DefaultTTL, ts, n.me
	if sign {
		if err := n.opts.Identity.Sign(p); err != nil {
			return err
		}
	}
	n.seen.check(packetKey(p), n.nowMS())
	targets := n.allLinks("")
	// A directed packet to a directly linked peer goes only on its link.
	if p.Recipient != nil {
		if q := n.peers[*p.Recipient]; q != nil && q.link != "" && n.links[q.link] != nil {
			targets = []string{q.link}
		}
	}
	for _, l := range targets {
		n.sendOn(l, p)
	}
	return nil
}

func (n *Node) allLinks(except string) []string {
	out := make([]string, 0, len(n.links))
	for id := range n.links {
		if id != except {
			out = append(out, id)
		}
	}
	return out
}

// sendOn encodes a packet for one link, fragmenting it when it does not fit.
func (n *Node) sendOn(linkID string, p *Packet) {
	l := n.links[linkID]
	if l == nil || n.opts.Send == nil {
		return
	}
	frame, err := p.Encode(padsOnAir(p.Type))
	if err != nil {
		n.opts.Log.Debug().Err(err).Msg("Bitchat: could not encode a packet")
		return
	}
	if len(frame) <= l.maxFrame {
		n.opts.Send(linkID, frame)
		return
	}
	overhead := fragmentHeader + 1
	if len(p.Route) > 0 {
		// A routed packet's fragments are v2 frames: the longer header, then the hops after their count.
		overhead += V2HeaderSize - V1HeaderSize + len(p.Route)*IDSize
	}
	chunk := min(DefaultFragmentSize, l.maxFrame-overhead)
	frags, err := SplitFrame(p, frame, chunk, n.opts.Rand)
	if err != nil {
		return
	}
	for _, f := range frags {
		if b, err := f.Encode(false); err == nil {
			n.opts.Send(linkID, b)
		}
	}
}

// ---- receiving and relaying ----

func (n *Node) receive(linkID string, frame []byte) {
	if n.stopped {
		return
	}
	p, err := Decode(frame)
	if err != nil {
		return
	}
	if p.Sender == n.me {
		return
	}
	key := packetKey(p)
	if n.seen.check(key, n.nowMS()) {
		// A duplicate from another link: that link has it already.
		if r := n.relays[key]; r != nil {
			delete(r.targets, linkID)
			if len(r.targets) == 0 {
				r.timer.Stop()
				delete(n.relays, key)
			}
		}
		return
	}
	forMe := p.Recipient == nil || *p.Recipient == n.me
	if forMe {
		n.handle(linkID, p)
	}
	if p.Recipient == nil || *p.Recipient != n.me {
		n.scheduleRelay(linkID, key, p)
	}
}

// scheduleRelay forwards a packet with TTL − 1 after a jitter, to every link but the one it came on.
func (n *Node) scheduleRelay(from, key string, p *Packet) {
	if p.TTL <= 1 || p.Type == TypeRequestSync {
		return
	}
	targets := map[string]bool{}
	for _, l := range n.allLinks(from) {
		targets[l] = true
	}
	if len(targets) == 0 {
		return
	}
	relay := *p
	relay.TTL = p.TTL - 1
	if p.Recipient == nil && len(n.links) >= denseDegree && relay.TTL > denseTTL {
		relay.TTL = denseTTL
	}
	var delay time.Duration
	switch {
	case p.Type == TypeFragment:
		delay = n.jitter(0, 25*time.Millisecond)
	case p.Recipient != nil:
		delay = n.jitter(n.opts.JitterMin/2, n.opts.JitterMin*4)
	default:
		delay = n.jitter(n.opts.JitterMin, n.opts.JitterMax)
	}
	r := &pendingRelay{targets: targets}
	n.relays[key] = r
	r.timer = n.after(delay, func() {
		if n.relays[key] != r || n.stopped {
			return
		}
		delete(n.relays, key)
		for l := range r.targets {
			n.sendOn(l, &relay)
		}
	})
}

// handle processes a packet addressed to this node or to everyone.
func (n *Node) handle(linkID string, p *Packet) {
	switch p.Type {
	case TypeAnnounce:
		n.handleAnnounce(linkID, p)
	case TypeMessage:
		n.handlePublic(p)
	case TypeLeave:
		n.handleLeave(p)
	case TypeNoiseHandshake:
		if p.Recipient != nil {
			n.handleHandshake(p)
		}
	case TypeNoiseEncrypted:
		if p.Recipient != nil {
			n.handleEncrypted(p)
		}
	case TypeFragment:
		f, err := DecodeFragment(p.Payload)
		if err != nil {
			return
		}
		frame := n.reasm.add(p.Sender, f, n.nowMS())
		if frame == nil {
			return
		}
		whole, err := Decode(frame)
		if err != nil || whole.Sender != p.Sender || whole.Type != f.OriginalType {
			return
		}
		// The frame inside keeps the TTL it was sent with; the hops are counted on its fragments, so
		// only a whole packet whose fragments were not relayed is heard directly.
		whole.TTL = p.TTL
		// The fragments were relayed already; the whole packet is only handled here.
		// A relay whose next link is smaller splits a fragment again, so the whole may be a fragment.
		if !n.seen.check(packetKey(whole), n.nowMS()) && (whole.Recipient == nil || *whole.Recipient == n.me) {
			n.handle(linkID, whole)
		}
	}
}

func (n *Node) handleAnnounce(linkID string, p *Packet) {
	a, err := DecodeAnnouncement(p.Payload)
	if err != nil || len(a.NoiseKey) != 32 {
		return
	}
	if PeerIDOf(a.NoiseKey) != p.Sender {
		n.opts.Log.Debug().Msg("Bitchat: announcement sender does not match its key")
		return
	}
	if !Verify(p, a.SigningKey) {
		n.opts.Log.Debug().Msg("Bitchat: announcement signature failed")
		return
	}
	q := n.peers[p.Sender]
	if q != nil && q.signingKey != nil && !bytes.Equal(q.signingKey, a.SigningKey) {
		n.opts.Log.Warn().Msg("Bitchat: a peer's signing key changed; announcement ignored")
		return
	}
	isNew := q == nil
	if isNew {
		if !n.roomForPeer() {
			return
		}
		q = &peer{}
		n.peers[p.Sender] = q
	}
	returning := !q.present
	nickname := sanitizeNick(a.Nickname)
	renamed := q.info.Nickname != nickname
	q.noiseKey, q.signingKey = a.NoiseKey, a.SigningKey
	q.info.ID, q.info.Nickname, q.info.Fingerprint = p.Sender, nickname, Fingerprint(a.NoiseKey)
	q.info.Unnamed = false
	q.lastSeen, q.present = n.opts.Now(), true
	if p.TTL == DefaultTTL {
		// Not relayed: the sender is on this link.
		q.link, q.info.Direct = linkID, true
		if l := n.links[linkID]; l != nil {
			id := p.Sender
			l.peer = &id
		}
	}
	if isNew || returning || renamed {
		info := q.info
		info.LastSeen = q.lastSeen
		n.opts.Events.PeerSeen(info)
	}
	n.updateNearby()
	if returning {
		delete(n.retries, p.Sender)
		n.flushPending(p.Sender)
		n.flushOutbox(p.Sender, 0)
	}
}

// roomForPeer makes room for one more peer. At maxPeers it forgets the one heard longest ago that has
// no link and nothing waiting for it; false means every peer is still needed.
func (n *Node) roomForPeer() bool {
	if len(n.peers) < maxPeers {
		return true
	}
	var oldest PeerID
	var at time.Time
	found := false
	for id, q := range n.peers {
		if (q.link != "" && n.links[q.link] != nil) || len(n.outbox[id]) > 0 || len(n.pending[id]) > 0 {
			continue
		}
		if !found || q.lastSeen.Before(at) {
			oldest, at, found = id, q.lastSeen, true
		}
	}
	if found {
		delete(n.peers, oldest)
		delete(n.sessions, oldest)
		delete(n.early, oldest)
		delete(n.retries, oldest)
	}
	return found
}

func (n *Node) handleLeave(p *Packet) {
	q := n.peers[p.Sender]
	if q == nil || !Verify(p, q.signingKey) {
		return
	}
	q.present = false
	n.updateNearby()
}

func (n *Node) handlePublic(p *Packet) {
	q := n.peers[p.Sender]
	info := unnamedPeer(p.Sender)
	if q != nil {
		// Without an announcement there is no key to check with, as for a peer not seen at all. With
		// one, a missing signature is refused too: leaving it off would let anyone write in the
		// peer's name.
		if q.signingKey != nil && !Verify(p, q.signingKey) {
			n.opts.Log.Debug().Bool("signed", p.Signature != nil).Msg("Bitchat: public message signature failed")
			return
		}
		info = q.info
		q.lastSeen = n.opts.Now()
	}
	n.opts.Events.PublicMessage(info, publicID(p), string(p.Payload), time.UnixMilli(int64(p.Timestamp)))
}

// unnamedPeer is a peer known only by its ID.
func unnamedPeer(id PeerID) PeerInfo {
	return PeerInfo{ID: id, Nickname: "anon" + id.String()[:4], Unnamed: true}
}

// publicID names a public message by its sender, time and content, the same on every node.
func publicID(p *Packet) string {
	sum := sha256.Sum256([]byte(packetKey(p)))
	return "pub-" + hex.EncodeToString(sum[:12])
}

// ---- presence ----

func (n *Node) scheduleAnnounce(d time.Duration) {
	if n.stopped {
		return
	}
	if n.annTimer != nil {
		n.annTimer.Stop()
	}
	n.annTimer = n.after(d, func() {
		if len(n.links) == 0 || n.stopped {
			n.annTimer = nil
			return
		}
		if wait := minAnnounceSpacing - n.opts.Now().Sub(n.lastAnn); wait > 0 {
			// Too soon after the last one: a link that just came up still hears it once the spacing passed.
			n.scheduleAnnounce(wait)
			return
		}
		n.announce()
		n.scheduleAnnounce(n.jitter(n.opts.AnnounceMin, n.opts.AnnounceMax))
	})
}

func (n *Node) announce() {
	a := &Announcement{Nickname: n.nickname, NoiseKey: n.opts.Identity.NoisePublic,
		SigningKey: n.opts.Identity.SigningPublic()}
	for _, l := range n.links {
		if l.peer != nil && len(a.Neighbors) < 10 {
			a.Neighbors = append(a.Neighbors, *l.peer)
		}
	}
	payload, err := a.Encode()
	if err != nil {
		return
	}
	n.lastAnn = n.opts.Now()
	_ = n.originate(&Packet{Type: TypeAnnounce, Payload: payload}, true)
}

func (n *Node) updateNearby() {
	now := n.opts.Now()
	c := 0
	for _, q := range n.peers {
		if q.present && (now.Sub(q.lastSeen) <= reachableFor || (q.link != "" && n.links[q.link] != nil)) {
			c++
		} else {
			q.present = false
		}
	}
	if c != n.nearby {
		n.nearby = c
		n.opts.Events.NearbyChanged(c)
	}
}

// sweep ages peers, handshakes and the outbox.
func (n *Node) sweep() {
	if n.stopped {
		return
	}
	n.updateNearby()
	n.reasm.expire(n.nowMS())
	now := n.opts.Now()
	for id, s := range n.sessions {
		if !s.established() && now.UnixMilli()-s.startedMS > handshakeTimeout.Milliseconds() {
			delete(n.sessions, id)
			delete(n.early, id)
		}
	}
	for to, box := range n.outbox {
		kept := box[:0]
		due := false
		for _, m := range box {
			if now.Sub(m.created) > outboxTTL {
				n.opts.Events.MessageStatus(m.id, "failed", "Not delivered within 24 hours")
				continue
			}
			due = due || m.attempts == 0 || now.Sub(m.lastSent) >= ackTimeout
			kept = append(kept, m)
		}
		if len(kept) == 0 {
			delete(n.outbox, to)
			continue
		}
		n.outbox[to] = kept
		// Not sent yet, or no receipt in time: send while the peer is in range.
		if due && n.canReach(to) {
			n.flushOutbox(to, ackTimeout)
		}
	}
	for to := range n.pending {
		if n.canReach(to) {
			n.flushPending(to)
		}
	}
}

// canReach reports whether the sweep may write to a peer: it is in range, and has a session or its
// next handshake is due.
func (n *Node) canReach(to PeerID) bool {
	q := n.peers[to]
	if q == nil || !q.present {
		return false
	}
	if s := n.sessions[to]; s != nil {
		return s.established()
	}
	return !n.opts.Now().Before(n.retries[to].next)
}

// ---- private messages ----

// newOnly makes flushOutbox send only the messages that were never sent.
const newOnly = time.Duration(-1)

// flushOutbox sends a peer's queued messages over its session, or starts one. A message sent before
// goes again, as one more attempt, when that was at least resend ago. Without a link nothing is sent
// and no attempt is used.
func (n *Node) flushOutbox(to PeerID, resend time.Duration) {
	box := n.outbox[to]
	if len(box) == 0 || len(n.links) == 0 {
		return
	}
	s := n.sessions[to]
	if s == nil || !s.established() {
		if q := n.peers[to]; q != nil && q.present {
			n.startHandshake(to)
		}
		return
	}
	kept := box[:0]
	for _, m := range box {
		if m.attempts > 0 && (resend < 0 || n.opts.Now().Sub(m.lastSent) < resend) {
			kept = append(kept, m)
			continue
		}
		if m.permit != nil {
			allowed, err := m.permit()
			if err != nil {
				kept = append(kept, m)
				continue
			}
			if !allowed {
				n.opts.Events.MessageStatus(m.id, "failed", "The reviewed private message route changed")
				continue
			}
		}
		m.attempts++
		if m.attempts > outboxMaxAttempts {
			n.opts.Events.MessageStatus(m.id, "failed", "Not delivered after 8 attempts")
			continue
		}
		body, err := (&PrivateMessage{MessageID: m.id, Content: m.text}).Encode()
		if err != nil {
			n.opts.Events.MessageStatus(m.id, "failed", err.Error())
			continue
		}
		m.lastSent = n.opts.Now()
		if n.sendEncrypted(to, s, append([]byte{NoisePrivateMessage}, body...)) == nil {
			n.opts.Events.MessageStatus(m.id, "sent", "")
		}
		kept = append(kept, m)
	}
	n.outbox[to] = kept
}

func (n *Node) clearOutbox(to PeerID, id string) bool {
	box := n.outbox[to]
	for i, m := range box {
		if m.id == id {
			n.outbox[to] = append(box[:i:i], box[i+1:]...)
			return true
		}
	}
	return false
}

// sendPrivatePayload sends a typed private payload that nothing acknowledges, such as a read receipt.
// It waits until the peer is in range with a session; the newest outboxPerPeer are kept.
func (n *Node) sendPrivatePayload(to PeerID, typed []byte) {
	n.pending[to] = append(n.pending[to], typed)
	if over := len(n.pending[to]) - outboxPerPeer; over > 0 {
		n.pending[to] = n.pending[to][over:]
	}
	if q := n.peers[to]; q != nil && q.present {
		n.flushPending(to)
	}
}

// flushPending sends the payloads waiting for a peer over its session, or starts one.
func (n *Node) flushPending(to PeerID) {
	if len(n.pending[to]) == 0 || len(n.links) == 0 {
		return
	}
	s := n.sessions[to]
	if s == nil || !s.established() {
		n.startHandshake(to)
		return
	}
	for _, typed := range n.pending[to] {
		_ = n.sendEncrypted(to, s, typed)
	}
	delete(n.pending, to)
}

func (n *Node) sendEncrypted(to PeerID, s *session, typed []byte) error {
	ct, err := s.encrypt(typed)
	if err != nil {
		return err
	}
	rid := to
	return n.originate(&Packet{Type: TypeNoiseEncrypted, Recipient: &rid, Payload: ct}, false)
}

func (n *Node) startHandshake(to PeerID) {
	if s := n.sessions[to]; s != nil {
		return // established, or a handshake is under way
	}
	s, err := newSession(n.opts.Identity, true, n.opts.Rand)
	if err != nil {
		return
	}
	msg, err := s.write()
	if err != nil {
		return
	}
	s.startedMS = n.nowMS()
	n.sessions[to] = s
	r := n.retries[to]
	r.wait = min(max(2*r.wait, handshakeRetryMin), handshakeRetryMax)
	r.next = n.opts.Now().Add(r.wait)
	n.retries[to] = r
	n.sendHandshake(to, msg)
}

func (n *Node) sendHandshake(to PeerID, msg []byte) {
	rid := to
	_ = n.originate(&Packet{Type: TypeNoiseHandshake, Recipient: &rid, Payload: msg}, false)
}

func (n *Node) handleHandshake(p *Packet) {
	from := p.Sender
	s := n.sessions[from]
	initiation := len(p.Payload) == 32
	if initiation {
		if s != nil && s.initiator && !s.established() && strings.Compare(n.me.String(), from.String()) < 0 {
			// Both started at once: the smaller peer ID stays the initiator.
			return
		}
		ns, err := newSession(n.opts.Identity, false, n.opts.Rand)
		if err != nil || ns.read(p.Payload) != nil {
			return
		}
		reply, err := ns.write()
		if err != nil {
			return
		}
		ns.startedMS = n.nowMS()
		n.sessions[from] = ns
		delete(n.early, from) // sealed for the handshake this one replaces
		n.sendHandshake(from, reply)
		return
	}
	if s == nil || s.established() {
		return
	}
	if err := s.read(p.Payload); err != nil {
		delete(n.sessions, from)
		return
	}
	if s.initiator && !s.established() {
		final, err := s.write()
		if err != nil {
			delete(n.sessions, from)
			return
		}
		n.sendHandshake(from, final)
	}
	if s.established() {
		n.sessionReady(from, s)
	}
}

// sessionReady checks the peer's static key against its ID, then sends what waited for it.
func (n *Node) sessionReady(from PeerID, s *session) {
	if PeerIDOf(s.remoteStatic) != from {
		n.opts.Log.Warn().Msg("Bitchat: a session's key does not match its peer ID; dropped")
		delete(n.sessions, from)
		return
	}
	q := n.peers[from]
	if q == nil {
		if !n.roomForPeer() {
			delete(n.sessions, from)
			return
		}
		q = &peer{info: unnamedPeer(from), lastSeen: n.opts.Now()}
		n.peers[from] = q
	}
	q.noiseKey = s.remoteStatic
	q.info.Fingerprint = Fingerprint(s.remoteStatic)
	delete(n.retries, from)
	n.flushPending(from)
	// Packets relayed faster than the last handshake message are opened now.
	early := n.early[from]
	delete(n.early, from)
	for _, p := range early {
		n.handleEncrypted(p)
	}
	n.flushOutbox(from, 0)
}

func (n *Node) handleEncrypted(p *Packet) {
	from := p.Sender
	s := n.sessions[from]
	if s == nil {
		// The peer still uses a session this node no longer has, as after a restart. A new
		// handshake replaces it, and the peer then sends again what was not acknowledged.
		if q := n.peers[from]; q != nil && q.present {
			n.startHandshake(from)
		}
		return
	}
	if !s.established() {
		// Relays jitter each packet, so one can overtake the handshake's last message. Only the
		// responder waits for that message: what reaches an initiator before its session is ready
		// was sealed for an older session.
		if !s.initiator && len(n.early[from]) < maxEarly {
			n.early[from] = append(n.early[from], p)
		}
		return
	}
	typed, err := s.decrypt(p.Payload)
	if err != nil {
		if err != errReplay {
			// The peer may have restarted with a new session; start over when there is mail.
			delete(n.sessions, from)
			if len(n.outbox[from]) > 0 || len(n.pending[from]) > 0 {
				n.startHandshake(from)
			}
		}
		return
	}
	if len(typed) == 0 {
		return
	}
	q := n.peers[from]
	if q != nil {
		q.lastSeen = n.opts.Now()
	}
	info := unnamedPeer(from)
	info.Fingerprint = Fingerprint(s.remoteStatic)
	if q != nil {
		info = q.info
	}
	body := typed[1:]
	switch typed[0] {
	case NoisePrivateMessage:
		m, err := DecodePrivateMessage(body)
		if err != nil {
			return
		}
		if !n.gotIDs[m.MessageID] {
			if err := n.opts.Events.PrivateMessage(info, m.MessageID, m.Content, time.UnixMilli(int64(p.Timestamp))); err != nil {
				return
			}
			n.gotIDs[m.MessageID] = true
			n.gotOrder = append(n.gotOrder, m.MessageID)
			if len(n.gotOrder) > recentPrivateIDs {
				delete(n.gotIDs, n.gotOrder[0])
				n.gotOrder = n.gotOrder[1:]
			}
		}
		// A copy that arrives again is acknowledged again: the first receipt may have been lost.
		_ = n.sendEncrypted(from, s, append([]byte{NoiseDelivered}, m.MessageID...))
	case NoiseDelivered:
		id := string(body)
		if n.clearOutbox(from, id) {
			n.opts.Events.MessageStatus(id, "delivered", "")
		}
	case NoiseReadReceipt:
		id := string(body)
		n.clearOutbox(from, id)
		n.opts.Events.MessageStatus(id, "read", "")
	}
}

// sanitizeNick keeps a nickname printable and short.
func sanitizeNick(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 32 {
		s = string(r[:32])
	}
	if strings.TrimSpace(s) == "" {
		return "anon"
	}
	return s
}

// NewMessageID returns a random message ID in the reference clients' UUID form.
func NewMessageID(rnd io.Reader) string {
	if rnd == nil {
		rnd = rand.Reader
	}
	var b [16]byte
	_, _ = io.ReadFull(rnd, b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := strings.ToUpper(hex.EncodeToString(b[:]))
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
