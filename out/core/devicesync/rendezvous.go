package devicesync

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"net/netip"
	"runtime"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"most/core/networks/bonjour"
)

const (
	rendezvousPath       = "/mux-device-sync/v1/route-check"
	rendezvousPeriod     = 30 * time.Second
	rendezvousWindow     = 12 * time.Second
	rendezvousProbeLimit = 4
	maxRendezvousLinks   = 4
)

var rendezvousService = dnsmessage.MustNewName("_mux-sync._tcp.local.")

type rendezvousLink struct {
	index  int
	prefix netip.Prefix
}

type rendezvousState struct {
	host   rendezvousLink
	cancel context.CancelFunc
	round  int64
}

// SetRendezvousLink supplies the current system Wi-Fi link on Android. A zero
// index or an empty prefix clears it, including on app background or Wi-Fi loss.
func (n *Node[T]) SetRendezvousLink(index int, prefixes []string) {
	var link rendezvousLink
	if index > 0 {
		for _, raw := range prefixes[:min(len(prefixes), maxHostCandidates)] {
			ip, err := netip.ParsePrefix(raw)
			if err == nil && validRendezvousPrefix(ip) && canBindLocalIP(ip.Addr()) {
				link = rendezvousLink{index, ip}
				break
			}
		}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.rendezvous.host == link {
		return
	}
	n.rendezvous.host = link
	if n.rendezvous.cancel != nil {
		n.rendezvous.cancel()
	}
	n.updateRendezvousLocked()
}

func validRendezvousPrefix(prefix netip.Prefix) bool {
	ip := prefix.Addr()
	return ip.Is4() && prefix.Bits() >= 8 && prefix.Bits() <= 30 &&
		(ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

func (n *Node[T]) WantsRendezvous() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.wantsRendezvousLocked()
}

func (n *Node[T]) wantsRendezvousLocked() bool {
	if !n.opts.LANRendezvous || n.closed || n.server == nil || !n.allowed() {
		return false
	}
	for _, peer := range n.peers {
		known, err := netip.ParseAddrPort(peer.Address)
		if err == nil && known.Addr().Is4() && canRetryPeerRoute(peer.status.Error) {
			return true
		}
	}
	return false
}

// Discovery windows use the same wall-clock cadence on each device. Otherwise
// short periodic windows on two independently started apps may never overlap.
func rendezvousWindowAt(now time.Time) (start, end time.Time, round int64) {
	start = now.Truncate(rendezvousPeriod)
	if start.Add(rendezvousWindow).Sub(now) < 4*time.Second {
		start = start.Add(rendezvousPeriod)
	}
	return start, start.Add(rendezvousWindow), start.Unix()
}

func (n *Node[T]) updateRendezvousLocked() {
	if !n.wantsRendezvousLocked() || (runtime.GOOS == "android" && n.rendezvous.host.index == 0) {
		if n.rendezvous.cancel != nil {
			n.rendezvous.cancel()
		}
		return
	}
	start, end, round := rendezvousWindowAt(time.Now())
	if n.rendezvous.cancel != nil || n.rendezvous.round == round {
		return
	}
	n.rendezvous.round = round
	ctx, cancel := context.WithDeadline(n.ctx, end)
	n.rendezvous.cancel = cancel
	port, link := n.saved.Port, n.rendezvous.host
	n.wg.Add(1)
	go func() {
		defer n.wg.Done()
		defer cancel()
		defer func() {
			n.mu.Lock()
			n.rendezvous.cancel = nil
			if n.rendezvous.host != link {
				n.rendezvous.round = 0
			}
			n.updateRendezvousLocked()
			n.mu.Unlock()
		}()
		wait := time.NewTimer(time.Until(start))
		defer wait.Stop()
		select {
		case <-ctx.Done():
			return
		case <-wait.C:
		}
		if n.allowed() && ctx.Err() == nil {
			n.discoverRoutes(ctx, port, rendezvousLinks(link))
		}
		// Keep the shared cadence even when there was no usable LAN interface.
		<-ctx.Done()
	}()
}

func rendezvousLinks(host rendezvousLink) []rendezvousLink {
	if host.index != 0 {
		return []rendezvousLink{host}
	}
	if runtime.GOOS != "darwin" {
		return nil
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var links []rendezvousLink
	for _, iface := range interfaces {
		if iface.Flags&(net.FlagUp|net.FlagMulticast) != net.FlagUp|net.FlagMulticast ||
			iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, raw := range addresses {
			prefix, err := netip.ParsePrefix(raw.String())
			if err == nil && validRendezvousPrefix(prefix) {
				links = append(links, rendezvousLink{iface.Index, prefix})
				break
			}
		}
		if len(links) == maxRendezvousLinks {
			break
		}
	}
	return links
}

type rendezvousAttempt struct {
	peer     string
	endpoint netip.AddrPort
}

type rendezvousBudget struct {
	mu   sync.Mutex
	used map[rendezvousAttempt]bool
}

func (b *rendezvousBudget) admit(attempt rendezvousAttempt) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.used) >= rendezvousProbeLimit || b.used[attempt] {
		return false
	}
	b.used[attempt] = true
	return true
}

func (n *Node[T]) discoverRoutes(ctx context.Context, port uint16, links []rendezvousLink) {
	var workers sync.WaitGroup
	budget := rendezvousBudget{used: make(map[rendezvousAttempt]bool)}
	for _, link := range links {
		workers.Add(1)
		go func() {
			defer workers.Done()
			if !n.allowed() || ctx.Err() != nil || !canBindLocalIP(link.prefix.Addr()) {
				return
			}
			conn, err := bonjour.OpenMulticast(&net.Interface{Index: link.index})
			if err != nil {
				return
			}
			defer conn.Close()
			if conn.Advertises() {
				n.exchangeRendezvous(ctx, conn, port, link, &budget)
			}
		}()
	}
	workers.Wait()
}

func (n *Node[T]) exchangeRendezvous(ctx context.Context, conn bonjour.PacketConn, port uint16,
	link rendezvousLink, budget *rendezvousBudget) {
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		return
	}
	announcement, err := rendezvousAnnouncement("mux-"+hex.EncodeToString(random[:]), port, link.prefix.Addr())
	if err != nil {
		return
	}
	query, err := (&dnsmessage.Message{Questions: []dnsmessage.Question{{
		Name: rendezvousService, Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET,
	}}}).Pack()
	if err != nil {
		return
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	send := func() {
		if n.allowed() && ctx.Err() == nil {
			_ = conn.WriteMulticast(announcement)
			_ = conn.WriteMulticast(query)
		}
	}
	send()
	repeat := time.AfterFunc(3*time.Second, send)
	defer repeat.Stop()
	lastAnswer := time.Now()
	buffer := make([]byte, 1440)
	for ctx.Err() == nil && n.allowed() {
		size, addr, err := conn.ReadFrom(buffer)
		if err != nil {
			return
		}
		if addr == nil {
			continue
		}
		source := addr.AddrPort()
		if !rendezvousSource(link.prefix, source) {
			continue
		}
		var message dnsmessage.Message
		if message.Unpack(buffer[:size]) != nil {
			continue
		}
		if !message.Response {
			if time.Since(lastAnswer) >= time.Second && asksForRendezvous(message) &&
				n.allowed() && ctx.Err() == nil {
				_ = conn.WriteMulticast(announcement)
				lastAnswer = time.Now()
			}
			continue
		}
		if candidate, ok := rendezvousAddress(message, source.Addr()); ok {
			n.probeRendezvous(ctx, link, candidate, budget)
		}
	}
}

func rendezvousSource(prefix netip.Prefix, source netip.AddrPort) bool {
	ip := source.Addr().Unmap()
	if source.Port() != 5353 || !prefix.Contains(ip) || ip == prefix.Addr() ||
		!(ip.IsPrivate() || ip.IsLinkLocalUnicast()) {
		return false
	}
	network := prefix.Masked().Addr()
	if ip == network {
		return false
	}
	broadcast := network.As4()
	for bit := prefix.Bits(); bit < 32; bit++ {
		broadcast[bit/8] |= byte(1 << (7 - bit%8))
	}
	return ip != netip.AddrFrom4(broadcast)
}

func asksForRendezvous(message dnsmessage.Message) bool {
	for _, question := range message.Questions {
		if question.Name == rendezvousService &&
			(question.Type == dnsmessage.TypePTR || question.Type == dnsmessage.TypeALL) &&
			uint16(question.Class)&0x7fff == uint16(dnsmessage.ClassINET) {
			return true
		}
	}
	return false
}

func rendezvousAnnouncement(label string, port uint16, ip netip.Addr) ([]byte, error) {
	const ttl = 15
	instance := dnsmessage.MustNewName(label + "." + rendezvousService.String())
	host := dnsmessage.MustNewName(label + ".local.")
	unique := dnsmessage.Class(uint16(dnsmessage.ClassINET) | 0x8000)
	return (&dnsmessage.Message{
		Header: dnsmessage.Header{Response: true, Authoritative: true},
		Answers: []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: rendezvousService, Class: dnsmessage.ClassINET, TTL: ttl},
			Body:   &dnsmessage.PTRResource{PTR: instance},
		}},
		Additionals: []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: instance, Class: unique, TTL: ttl},
			Body:   &dnsmessage.SRVResource{Port: port, Target: host},
		}, {
			Header: dnsmessage.ResourceHeader{Name: host, Class: unique, TTL: ttl},
			Body:   &dnsmessage.AResource{A: ip.As4()},
		}},
	}).Pack()
}

// Use only complete announcements whose address matches the packet source.
// Never resolve arbitrary names, use a proxy address, or follow an advertised URL.
func rendezvousAddress(message dnsmessage.Message, source netip.Addr) (netip.AddrPort, bool) {
	for _, answer := range message.Answers {
		pointer, ok := answer.Body.(*dnsmessage.PTRResource)
		if !ok || answer.Header.Name != rendezvousService || answer.Header.TTL == 0 ||
			uint16(answer.Header.Class)&0x7fff != uint16(dnsmessage.ClassINET) {
			continue
		}
		for _, field := range message.Additionals {
			srv, ok := field.Body.(*dnsmessage.SRVResource)
			if !ok || field.Header.Name != pointer.PTR || field.Header.TTL == 0 || srv.Port == 0 ||
				uint16(field.Header.Class)&0x7fff != uint16(dnsmessage.ClassINET) {
				continue
			}
			for _, host := range message.Additionals {
				a, ok := host.Body.(*dnsmessage.AResource)
				if ok && host.Header.Name == srv.Target && host.Header.TTL != 0 &&
					uint16(host.Header.Class)&0x7fff == uint16(dnsmessage.ClassINET) &&
					netip.AddrFrom4(a.A) == source.Unmap() {
					return netip.AddrPortFrom(source.Unmap(), srv.Port), true
				}
			}
		}
	}
	return netip.AddrPort{}, false
}

type rendezvousAck struct {
	Known bool `json:"known"`
}

func (n *Node[T]) probeRendezvous(ctx context.Context, link rendezvousLink, address netip.AddrPort,
	budget *rendezvousBudget) {
	n.mu.Lock()
	if !n.wantsRendezvousLocked() {
		n.mu.Unlock()
		return
	}
	type probe struct {
		peer   *peerState
		record peerRecord
	}
	var probes []probe
	identity := n.identity
	for _, peer := range n.peers {
		known, err := netip.ParseAddrPort(peer.Address)
		if err == nil && known == address {
			// The next scheduled check tries the saved address. No probe is needed.
			peer.retry = peerRetry{}
		} else if err == nil && known.Port() == address.Port() && canRetryPeerRoute(peer.status.Error) {
			probes = append(probes, probe{peer, peer.peerRecord})
		}
	}
	n.mu.Unlock()
	for _, probe := range probes {
		if ctx.Err() != nil || !n.allowed() {
			return
		}
		attempt := rendezvousAttempt{probe.record.ID, address}
		if !budget.admit(attempt) {
			continue
		}
		next := probe.record
		next.Address = address.String()
		callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		stop := context.AfterFunc(probe.peer.ctx, cancel)
		var reply rendezvousAck
		err := n.peerCallFrom(callCtx, identity, next, rendezvousPath, struct{}{}, &reply, 128, link.prefix.Addr())
		stop()
		cancel()
		if err != nil || !reply.Known || ctx.Err() != nil {
			continue
		}
		n.mu.Lock()
		if canRetryPeerRoute(probe.peer.status.Error) && ctx.Err() == nil {
			if _, saved := n.saveRecoveredAddressLocked(probe.peer, probe.record, address.String()); saved {
				n.queueLocked(probe.record.ID, false)
			}
		}
		n.mu.Unlock()
	}
}

func (n *Node[T]) serveRendezvous(w http.ResponseWriter, r *http.Request) {
	cert, err := parsePeerCertificate(r.TLS.PeerCertificates[0].Raw)
	if err != nil || decodeJSON(r.Body, &struct{}{}) != nil {
		http.Error(w, "device identity was not verified", http.StatusForbidden)
		return
	}
	n.mu.Lock()
	peer := n.peers[fingerprint(cert)]
	if !n.opts.LANRendezvous || peer == nil || n.closed {
		n.mu.Unlock()
		http.Error(w, "device is no longer paired", http.StatusForbidden)
		return
	}
	peer.active.Add(1)
	n.mu.Unlock()
	defer peer.active.Done()
	if !n.allowed() || peer.ctx.Err() != nil {
		http.Error(w, "device is no longer paired", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"known":true}`))
}
