package devicesync

import (
	"bytes"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"time"

	"most/core/contactsync"
	"most/core/followupsync"
)

const (
	pairPath              = "/mux-device-sync/v1/pair"
	historyPath           = "/mux-device-sync/v1/history"
	historyProgressHeader = "Mux-History-Progress"
	messagePath           = "/mux-device-sync/v1/message"
)

type pairRequest struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Token   []byte `json:"token"`
	Purpose string `json:"purpose,omitempty"`
}

type pairResponse struct {
	Paired  bool   `json:"paired"`
	Purpose string `json:"purpose,omitempty"`
}

type historyQuery struct {
	After int64 `json:"after"`
}

func validFingerprint(pin string) bool {
	hash, err := hex.DecodeString(pin)
	return err == nil && len(hash) == 32 && pin == strings.ToLower(pin)
}

func (n *Node[T]) listenLocked() error {
	if n.server != nil {
		return nil
	}
	next := n.saved
	if len(next.Cert) == 0 {
		cert, seed, err := newIdentity()
		if err != nil {
			return ErrUnavailable
		}
		next.Cert, next.Seed = cert, seed
	}
	identity, err := parseIdentity(next.Cert, next.Seed)
	if err != nil {
		return err
	}
	var listenConfig net.ListenConfig
	endpoint := netip.AddrPortFrom(netip.IPv6Unspecified(), next.Port).String()
	listener, err := listenConfig.Listen(n.ctx, "tcp", endpoint)
	if err != nil {
		return ErrUnavailable
	}
	if next.Port == 0 {
		next.Port = listener.Addr().(*net.TCPAddr).AddrPort().Port()
		if err := n.saveLocked(next); err != nil {
			_ = listener.Close()
			return err
		}
	}
	n.identity = identity
	n.server = &http.Server{
		Handler: http.HandlerFunc(n.serve),
		// Bound both silent handshakes and slow request bodies.
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       requestTimeout,
		WriteTimeout:      requestTimeout,
		IdleTimeout:       2 * time.Second,
		MaxHeaderBytes:    8192,
		ErrorLog:          log.New(io.Discard, "", 0),
		BaseContext:       func(net.Listener) context.Context { return n.ctx },
	}
	n.server.SetKeepAlivesEnabled(false)
	tlsConfig := &tls.Config{
		MinVersion:             tls.VersionTLS13,
		Certificates:           []tls.Certificate{identity},
		ClientAuth:             tls.RequireAnyClientCert,
		SessionTicketsDisabled: true,
	}
	server := n.server
	n.wg.Add(1)
	go func() {
		defer n.wg.Done()
		defer listener.Close()
		_ = server.Serve(tls.NewListener(&localListener{
			Listener: listener, allowLoopback: n.allowLoopback, slots: make(chan struct{}, maxRequests),
		}, tlsConfig))
		n.mu.Lock()
		if n.server == server {
			n.server = nil
		}
		n.mu.Unlock()
	}()
	return nil
}

func (n *Node[T]) stopIfUnusedLocked() {
	if len(n.peers) == 0 && n.invite == nil && !n.pairing {
		n.stopLocked()
	}
}

func (n *Node[T]) stopLocked() {
	if n.server != nil {
		server := n.server
		n.server = nil
		_ = server.Close()
	}
}

type localListener struct {
	net.Listener
	allowLoopback bool
	slots         chan struct{}
}

func (l *localListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		local := conn.LocalAddr().(*net.TCPAddr).AddrPort().Addr()
		remote := conn.RemoteAddr().(*net.TCPAddr).AddrPort().Addr()
		if validIP(local, l.allowLoopback) && validIP(remote, l.allowLoopback) {
			select {
			case l.slots <- struct{}{}:
				return &limitedConn{Conn: conn, slot: l.slots}, nil
			default:
			}
		}
		_ = conn.Close()
	}
}

type limitedConn struct {
	net.Conn
	slot chan struct{}
	once sync.Once
}

func (c *limitedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { <-c.slot })
	return err
}

func (n *Node[T]) serve(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		http.Error(w, "device sync unavailable", http.StatusServiceUnavailable)
		return
	}
	n.wg.Add(1)
	n.mu.Unlock()
	defer n.wg.Done()
	if r.Method != http.MethodPost || r.URL.RawQuery != "" ||
		r.Header.Get("Content-Type") != "application/json" ||
		r.TLS == nil || len(r.TLS.PeerCertificates) != 1 {
		http.Error(w, "invalid device sync request", http.StatusBadRequest)
		return
	}
	if !n.allowed() {
		http.Error(w, "device sync unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.URL.Path == analyzerOwnershipPath {
		r.Body = http.MaxBytesReader(w, r.Body, analyzerOwnershipLimit)
	} else if r.URL.Path == liveTextPath {
		r.Body = http.MaxBytesReader(w, r.Body, maxLiveTextBytes)
	} else if r.URL.Path != messagePath {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
	}
	switch r.URL.Path {
	case pairPath:
		n.acceptPair(w, r)
	case historyPath:
		n.serveHistory(w, r)
	case liveTextPath:
		n.serveLiveText(w, r)
	case messagePath:
		n.serveChat(w, r)
	case rendezvousPath:
		n.serveRendezvous(w, r)
	case contactsPath, orderedContactsPath:
		n.serveContacts(w, r)
	case chatPinsPath:
		n.serveChatPins(w, r)
	case followupsPath:
		n.serveFollowups(w, r)
	case followupDefaultPath:
		n.serveFollowupDefault(w, r)
	case analyzerOwnershipPath:
		n.serveAnalyzerOwnership(w, r)
	case accountHistoryPath:
		n.serveAccountHistory(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (n *Node[T]) acceptPair(w http.ResponseWriter, r *http.Request) {
	cert, err := parsePeerCertificate(r.TLS.PeerCertificates[0].Raw)
	if err != nil {
		http.Error(w, "device identity was not verified", http.StatusForbidden)
		return
	}
	peerID := fingerprint(cert)
	var req pairRequest
	if err := decodeJSON(r.Body, &req); err != nil || !validName(req.Name) ||
		len(req.Token) != 32 || !n.supportsPurpose(req.Purpose) || !validEndpoint(req.Address, n.allowLoopback) {
		http.Error(w, "invalid pairing request", http.StatusBadRequest)
		return
	}
	observed, observeErr := netip.ParseAddrPort(r.RemoteAddr)
	advertised, addressErr := netip.ParseAddrPort(req.Address)
	if observeErr != nil || addressErr != nil || observed.Addr().Unmap() != advertised.Addr().Unmap() {
		http.Error(w, "invalid device address", http.StatusBadRequest)
		return
	}
	if err := n.acceptInvite(peerRecord{ID: peerID, Name: req.Name, Address: req.Address, Purpose: req.Purpose}, req.Token); err != nil {
		http.Error(w, "device sync invitation refused", http.StatusForbidden)
		return
	}
	n.changed()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(pairResponse{Paired: true, Purpose: req.Purpose})
}

func (n *Node[T]) acceptInvite(record peerRecord, token []byte) error {
	if !n.allowed() {
		return ErrPaused
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed || n.identity.Leaf == nil || record.ID == fingerprint(n.identity.Leaf) ||
		n.invite == nil || n.invite.Purpose != record.Purpose || n.invite.Expires <= time.Now().Unix() ||
		subtle.ConstantTimeCompare(n.invite.Token, token) != 1 {
		return ErrInvalidInvite
	}
	if _, err := n.savePeerLocked(record); err != nil {
		return err
	}
	n.invite = nil
	return nil
}

func (n *Node[T]) serveHistory(w http.ResponseWriter, r *http.Request) {
	cert := r.TLS.PeerCertificates[0]
	peer := n.admit(fingerprint(cert), "")
	if peer == nil || !currentCertificate(cert) {
		if peer != nil {
			peer.active.Done()
		}
		http.Error(w, "device is no longer paired", http.StatusForbidden)
		return
	}
	defer peer.active.Done()
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	stop := context.AfterFunc(peer.ctx, cancel)
	defer stop()

	var query historyQuery
	if err := decodeJSON(r.Body, &query); err != nil || query.After < 0 {
		http.Error(w, "invalid history cursor", http.StatusBadRequest)
		return
	}
	n.observePeerAddress(peer, r.RemoteAddr)
	if r.Header.Get(liveTextHeader) == "1" {
		n.recordLiveTextReady(peer, "")
	}
	data, batch, err := n.historyPage(ctx, query.After)
	if err != nil || !n.allowed() || ctx.Err() != nil || peer.ctx.Err() != nil {
		http.Error(w, "history is unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if batch.Progress != "" {
		w.Header().Set(historyProgressHeader, batch.Progress)
	}
	if n.opts.ChatPins != nil {
		w.Header().Set(chatPinsHeader, "1")
	}
	if n.opts.LiveText != nil && n.opts.LiveText.Receive != nil {
		w.Header().Set(liveTextHeader, "1")
	}
	if _, err = w.Write(data); err == nil {
		n.recordSendingHistory(peer, batch)
	}
}

func (n *Node[T]) recordSendingHistory(peer *peerState, batch Batch[T]) {
	progress := historyProgress(batch)
	// A final nonempty response still needs a receiver commit. The next request acknowledges
	// that cursor. An empty final page already has the receiver at the source's current cursor.
	if progress == "caught_up" && batch.Cursor > batch.After {
		progress = "transferring"
	}
	n.mu.Lock()
	changed := !n.closed && n.peers[peer.ID] == peer && peer.status.SendingHistory != progress
	if changed {
		peer.status.SendingHistory = progress
	}
	n.mu.Unlock()
	if changed {
		n.changed()
	}
}

func (n *Node[T]) admit(id, purpose string) *peerState {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return nil
	}
	peer := n.peers[id]
	if peer == nil || !permits(peer.Purpose, purpose) {
		return nil
	}
	peer.active.Add(1)
	// A peer that reaches this device may be reachable again.
	peer.retry = peerRetry{}
	// The inviter may have attempted its initial pull before this peer stored
	// reciprocal trust. Retry once when the peer first proves it is ready.
	if !peer.acceptedHistory {
		peer.acceptedHistory = true
		if !peer.status.Connected {
			n.queueLocked(id, false)
		}
	}
	return peer
}

func (n *Node[T]) historyPage(ctx context.Context, after int64) ([]byte, Batch[T], error) {
	for limit := maxBatchRecords; limit > 0; limit /= 2 {
		batch, err := n.opts.Export(ctx, after, limit)
		if err != nil || !validBatch(batch, after) || len(batch.Changes) > limit {
			return nil, Batch[T]{}, ErrInvalidResponse
		}
		data, err := json.Marshal(batch)
		if err != nil {
			return nil, Batch[T]{}, ErrInvalidResponse
		}
		if len(data) <= maxBatchBytes {
			return data, batch, nil
		}
	}
	return nil, Batch[T]{}, ErrInvalidResponse
}

func pinnedPeerTLS(identity tls.Certificate, pin string) *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{identity},
		// Device certificates are self-signed. TLS verifies key possession and this
		// callback substitutes the explicitly paired certificate pin for a public CA.
		InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) != 1 || !currentCertificate(state.PeerCertificates[0]) ||
				fingerprint(state.PeerCertificates[0]) != pin {
				return ErrUntrusted
			}
			return nil
		},
	}
}

func (n *Node[T]) peerCall(ctx context.Context, identity tls.Certificate, peer peerRecord,
	path string, request, response any, maxBytes int64) error {
	return n.peerCallFrom(ctx, identity, peer, path, request, response, maxBytes, netip.Addr{})
}

func (n *Node[T]) peerCallFrom(ctx context.Context, identity tls.Certificate, peer peerRecord,
	path string, request, response any, maxBytes int64, localIP netip.Addr) error {
	if !validEndpoint(peer.Address, n.allowLoopback) {
		return ErrInvalidAddress
	}
	data, err := json.Marshal(request)
	if err != nil {
		return ErrInvalidResponse
	}
	timeout, answerTimeout := requestTimeout, 5*time.Second
	if path == messagePath {
		// The wait for an answer includes what the system still holds of the request, so a slow link
		// needs the whole limit for it.
		timeout = chatTimeout(int64(len(data)))
		answerTimeout = max(answerTimeout, timeout-requestTimeout)
	}
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	if localIP.IsValid() {
		dialer.LocalAddr = net.TCPAddrFromAddrPort(netip.AddrPortFrom(localIP, 0))
	}
	transport := &http.Transport{
		DialContext:            dialer.DialContext,
		TLSClientConfig:        pinnedPeerTLS(identity, peer.ID),
		TLSHandshakeTimeout:    4 * time.Second,
		ResponseHeaderTimeout:  answerTimeout,
		MaxResponseHeaderBytes: 8192,
		DisableKeepAlives:      true,
		DisableCompression:     true,
	}
	defer transport.CloseIdleConnections()
	client := http.Client{
		Transport: transport, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	var sent io.Reader = bytes.NewReader(data)
	if path == messagePath {
		sent = allowedReader{sent, n.allowed}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+peer.Address+path, sent)
	if err != nil {
		return ErrInvalidAddress
	}
	req.ContentLength = int64(len(data))
	req.Header.Set("Content-Type", "application/json")
	if path == historyPath && n.opts.LiveText != nil && n.opts.LiveText.Receive != nil {
		req.Header.Set(liveTextHeader, "1")
	}
	res, err := client.Do(req)
	if err != nil {
		return peerDialError(err)
	}
	defer res.Body.Close()
	if (path == contactsPath || path == orderedContactsPath) && res.StatusCode == http.StatusNotFound {
		return contactsync.ErrDisabled
	}
	if (path == followupsPath || path == followupDefaultPath) && res.StatusCode == http.StatusNotFound {
		return followupsync.ErrDisabled
	}
	if path == analyzerOwnershipPath && res.StatusCode == http.StatusNotFound {
		return ErrAnalyzerOwnershipUnsupported
	}
	if path == accountHistoryPath && res.StatusCode == http.StatusNotFound {
		return ErrAccountHistoryUnsupported
	}
	if res.StatusCode == http.StatusForbidden {
		if path == pairPath {
			return ErrInvalidInvite
		}
		return ErrUntrusted
	}
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/json" ||
		res.ContentLength > maxBytes {
		return ErrInvalidResponse
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil || int64(len(body)) > maxBytes {
		return ErrInvalidResponse
	}
	if err := decodeJSON(bytes.NewReader(body), response); err != nil {
		return ErrInvalidResponse
	}
	// Earlier peers keep the same strict JSON body and ignore optional HTTP headers.
	if batch, ok := response.(*Batch[T]); ok && path == historyPath {
		batch.Progress = res.Header.Get(historyProgressHeader)
		if n.opts.ChatPins != nil && peer.Purpose == purposeBoth {
			n.recordChatPinSupport(peer, res.Header.Get(chatPinsHeader) == "1")
		}
		if res.Header.Get(liveTextHeader) == "1" {
			n.mu.Lock()
			current := n.peers[peer.ID]
			n.mu.Unlock()
			if current != nil {
				n.recordLiveTextReady(current, peer.Address)
			}
		}
	}
	return nil
}

type peerRouteError struct {
	status     string
	dialFailed bool
	cause      error // the transport's own error, which the message leaves out
}

func (e peerRouteError) Error() string { return ErrUnavailable.Error() }
func (e peerRouteError) Unwrap() error { return ErrUnavailable }

func peerDialError(err error) error {
	var op *net.OpError
	var transport net.Error
	route := peerRouteError{
		status:     peerDisconnected,
		dialFailed: errors.As(err, &op) && op.Op == "dial",
		cause:      err,
	}
	switch {
	case errors.Is(err, ErrUntrusted):
		return ErrUntrusted
	case errors.Is(err, ErrPaused):
		return ErrPaused
	case errors.Is(err, syscall.ECONNREFUSED):
		route.status = "peer_refused"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		route.status = "peer_no_route"
	case errors.As(err, &transport) && transport.Timeout():
		route.status = "peer_timed_out"
	}
	return route
}

func peerConnectionFailed(err error) bool {
	var route peerRouteError
	return errors.As(err, &route) && route.dialFailed
}

func peerFailureStatus(err error) string {
	var route peerRouteError
	switch {
	case errors.Is(err, ErrUntrusted):
		return "peer_untrusted"
	case errors.As(err, &route):
		return route.status
	case errors.Is(err, ErrInvalidResponse):
		return incompatibleState
	default:
		return peerDisconnected
	}
}

func chatPeerFailureStatus(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrPaused):
		return "paused"
	case errors.Is(err, ErrInvalidResponse):
		return "chat_unavailable"
	default:
		return peerFailureStatus(err)
	}
}

func canRetryPeerRoute(status string) bool {
	switch status {
	case peerDisconnected, "peer_refused", "peer_no_route", "peer_timed_out", "peer_untrusted":
		return true
	default:
		return false
	}
}
