package localsend

import (
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Self-healing (localsend.md "Self-healing"): a supervisor reopens the transfer listener and the
// discovery socket with backoff, probes the listener, rejoins a quiet group and follows interface
// changes where no managed link supplies them.

// backoff is an exponential retry schedule; the zero value retries at once.
type backoff struct {
	fails int
	next  time.Time
}

func (b *backoff) due(now time.Time) bool { return !now.Before(b.next) }

func (b *backoff) failed(now time.Time, min, max time.Duration) time.Duration {
	d := min
	for i := 0; i < b.fails && d < max; i++ {
		d *= 2
	}
	if d > max {
		d = max
	}
	b.fails++
	b.next = now.Add(d)
	return d
}

// errClass names an error without its addresses, for logs.
func errClass(err error) string {
	if err == nil {
		return ""
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno.Error()
	}
	if errors.Is(err, net.ErrClosed) {
		return "closed"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "timeout"
	}
	return fmt.Sprintf("%T", err)
}

func (p *Peer) listen(network, addr string) (net.Listener, error) {
	if p.opt.Listen != nil {
		return p.opt.Listen(network, addr)
	}
	return net.Listen(network, addr)
}

func (p *Peer) joinMulticast(interfaces []net.Interface) (Multicast, error) {
	if p.opt.JoinMulticast != nil {
		return p.opt.JoinMulticast(interfaces)
	}
	return listenUDP(MulticastGroup, DefaultPort, interfaces)
}

func (p *Peer) networkKey() string {
	if p.opt.NetworkKey != nil {
		return p.opt.NetworkKey()
	}
	return interfacesKey()
}

// interfacesKey lists the multicast interfaces with their IPv4 addresses, sorted.
func interfacesKey() string {
	var parts []string
	for _, ifi := range multicastInterfaces() {
		addrs, _ := ifi.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				parts = append(parts, ifi.Name+"/"+strconv.Itoa(ifi.Index)+"/"+n.String())
			}
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func (p *Peer) probe(port int) error {
	if p.opt.Probe != nil {
		return p.opt.Probe(port)
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 2*time.Second)
	if err != nil {
		return err
	}
	return c.Close()
}

// kickHealth runs the supervisor now.
func (p *Peer) kickHealth() {
	select {
	case p.health <- struct{}{}:
	default:
	}
}

// supervise checks the peer every HealthInterval, and at once when kicked, until it stops.
func (p *Peer) supervise() {
	defer p.wg.Done()
	timer := time.NewTimer(p.opt.HealthInterval)
	defer timer.Stop()
	lastTick := time.Now()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-timer.C:
		case <-p.health:
		}
		if p.ctx.Err() != nil {
			return
		}
		now := time.Now()
		periodic := now.Sub(lastTick) >= p.opt.HealthInterval
		if periodic {
			lastTick = now
		}
		p.check(now, periodic)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(p.nextCheck(now, lastTick))
	}
}

// nextCheck is the earlier of the next periodic check and a due retry.
func (p *Peer) nextCheck(now, lastTick time.Time) time.Duration {
	next := lastTick.Add(p.opt.HealthInterval)
	p.mu.Lock()
	if p.ln == nil && p.listenRetry.next.Before(next) {
		next = p.listenRetry.next
	}
	if p.mc == nil && p.opt.Multicast == nil && p.joinRetry.fails > 0 && p.joinRetry.next.Before(next) {
		next = p.joinRetry.next
	}
	p.mu.Unlock()
	d := next.Sub(now)
	if d < time.Millisecond {
		d = time.Millisecond
	}
	return d
}

func (p *Peer) check(now time.Time, periodic bool) {
	p.checkListener(now, periodic)
	if periodic && !p.opt.ManagedLink {
		p.checkInterfaces()
	}
	p.checkDiscovery(now, periodic)
}

// checkListener reopens a failed listener and probes a running one.
func (p *Peer) checkListener(now time.Time, periodic bool) {
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	ln, port := p.ln, p.port
	if ln != nil {
		p.mu.Unlock()
		if !periodic {
			return
		}
		if err := p.probe(port); err != nil {
			p.mu.Lock()
			p.probeFails++
			fails := p.probeFails
			p.mu.Unlock()
			p.log.Warn().Str("error", errClass(err)).Int("port", port).Int("failures", fails).Msg("LocalSend listener self-probe failed")
			if fails >= 2 {
				// Serving ends with the listener; its goroutine reports it and reopening follows.
				_ = ln.Close()
			}
			return
		}
		p.mu.Lock()
		if p.probeFails > 0 {
			p.log.Info().Int("port", port).Msg("LocalSend listener self-probe recovered")
		}
		p.probeFails = 0
		p.mu.Unlock()
		return
	}
	if !p.listenRetry.due(now) {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	next, err := p.reopenListener(port)
	p.mu.Lock()
	if err != nil {
		wait := p.listenRetry.failed(now, p.opt.RetryMin, p.opt.RetryMax)
		p.mu.Unlock()
		p.log.Warn().Str("error", errClass(err)).Dur("retry_in", wait).Msg("LocalSend listener could not reopen")
		return
	}
	if p.stopped {
		p.mu.Unlock()
		_ = next.Close()
		return
	}
	newPort := next.Addr().(*net.TCPAddr).Port
	p.port = newPort
	p.probeFails = 0
	p.listenRetry = backoff{}
	p.serveLocked(next)
	p.mu.Unlock()
	p.log.Info().Int("port", newPort).Bool("port_changed", newPort != port).Msg("LocalSend listener reopened")
	if newPort != port {
		p.Announce()
	}
}

// reopenListener prefers the previous port, then the configured address, then any free port.
func (p *Peer) reopenListener(port int) (net.Listener, error) {
	host := ""
	if p.opt.ListenAddr != "" {
		if h, _, err := net.SplitHostPort(p.opt.ListenAddr); err == nil {
			host = h
		}
	}
	ln, err := p.listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err == nil {
		return ln, nil
	}
	if p.opt.ListenAddr != "" {
		return p.listen("tcp", p.opt.ListenAddr)
	}
	return p.listen("tcp", ":0")
}

// checkInterfaces follows interface and address changes where no managed link reports them.
func (p *Peer) checkInterfaces() {
	key := p.networkKey()
	p.mu.Lock()
	if p.stopped || key == p.netKey {
		p.mu.Unlock()
		return
	}
	p.netKey = key
	p.linkEpoch++
	p.devices = map[string]*Device{}
	p.announceSent, p.announceReceived, p.lastConfirmed = time.Time{}, time.Time{}, time.Time{}
	if p.opt.Multicast == nil && p.mc != nil {
		_ = p.mc.Close()
		p.mc = nil
	}
	p.joinRetry = backoff{}
	p.mu.Unlock()
	p.log.Info().Bool("has_network", key != "").Msg("LocalSend network changed; rejoining discovery")
	p.discoveryChanged()
	p.refresh(false)
}

// checkDiscovery rejoins a lost or quiet group and asks for a missing managed link.
func (p *Peer) checkDiscovery(now time.Time, periodic bool) {
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	if p.opt.ManagedLink && !p.link.IPv4.IsValid() {
		first := !p.waitingLink
		p.waitingLink = true
		p.mu.Unlock()
		if periodic || first {
			if first {
				p.log.Info().Msg("LocalSend waiting for a Wi-Fi link; asking the app")
			}
			if p.opt.NeedLink != nil {
				p.opt.NeedLink()
			}
		}
		return
	}
	if p.opt.Multicast != nil {
		p.mu.Unlock()
		return
	}
	if p.mc == nil {
		if !p.joinRetry.due(now) {
			p.mu.Unlock()
			return
		}
		retried := p.joinRetry.fails > 0
		err := p.tryRejoinLocked()
		if err == nil && p.mc == nil {
			// Nothing to join on (no interface yet); the next periodic check tries again.
			p.mu.Unlock()
			return
		}
		if err != nil {
			wait := p.joinRetry.failed(now, p.opt.RetryMin, p.opt.RetryMax)
			p.mu.Unlock()
			p.log.Warn().Str("error", errClass(err)).Dur("retry_in", wait).Msg("LocalSend discovery could not rejoin")
			return
		}
		p.mu.Unlock()
		p.log.Info().Bool("after_failures", retried).Msg("LocalSend discovery rejoined")
		p.Announce()
		return
	}
	heard := p.mcJoined
	if p.announceReceived.After(heard) {
		heard = p.announceReceived
	}
	if !periodic || now.Sub(heard) < p.opt.QuietRejoin {
		p.mu.Unlock()
		return
	}
	_ = p.mc.Close()
	p.mc = nil
	err := p.tryRejoinLocked()
	if err != nil {
		p.joinRetry.failed(now, p.opt.RetryMin, p.opt.RetryMax)
	}
	p.mu.Unlock()
	if err != nil {
		p.log.Warn().Str("error", errClass(err)).Msg("LocalSend discovery was quiet and could not rejoin")
		return
	}
	p.log.Info().Dur("quiet", p.opt.QuietRejoin).Msg("LocalSend discovery was quiet; rejoined and announcing")
	p.Announce()
}
