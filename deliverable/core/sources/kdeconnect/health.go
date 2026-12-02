package kdeconnect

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

// Self-healing (kdeconnect.md "Self-healing"): a supervisor reopens the TCP listener and the UDP
// discovery socket with backoff, probes the listener and announces again on interface changes.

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

// temporaryAccept: an accept error after which the listener still works.
func temporaryAccept(err error) bool {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case syscall.EMFILE, syscall.ENFILE, syscall.ENOBUFS, syscall.ENOMEM, syscall.ECONNABORTED, syscall.EINTR:
			return true
		}
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func (n *Node) listen(network, addr string) (net.Listener, error) {
	if n.opts.Listen != nil {
		return n.opts.Listen(network, addr)
	}
	return net.Listen(network, addr)
}

func (n *Node) networkKey() string {
	if n.opts.NetworkKey != nil {
		return n.opts.NetworkKey()
	}
	ifs, err := net.Interfaces()
	if err != nil {
		return "" // Android limits the list; the app reports network changes instead.
	}
	var parts []string
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
				parts = append(parts, ifc.Name+"/"+ipn.String())
			}
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func (n *Node) probe(port int) error {
	if n.opts.Probe != nil {
		return n.opts.Probe(port)
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 2*time.Second)
	if err != nil {
		return err
	}
	return c.Close()
}

func (n *Node) kickHealth() {
	n.mu.Lock()
	h := n.health
	n.mu.Unlock()
	select {
	case h <- struct{}{}:
	default:
	}
}

func (n *Node) supervise(stop, kick chan struct{}) {
	defer n.wg.Done()
	timer := time.NewTimer(n.opts.HealthInterval)
	defer timer.Stop()
	lastTick := time.Now()
	for {
		select {
		case <-stop:
			return
		case <-timer.C:
		case <-kick:
		}
		now := time.Now()
		periodic := now.Sub(lastTick) >= n.opts.HealthInterval
		if periodic {
			lastTick = now
		}
		n.checkTCP(now, periodic)
		n.checkUDP(now, periodic)
		if periodic {
			n.checkInterfaces()
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(n.nextCheck(now, lastTick))
	}
}

func (n *Node) nextCheck(now, lastTick time.Time) time.Duration {
	next := lastTick.Add(n.opts.HealthInterval)
	n.mu.Lock()
	if n.tcp == nil && n.tcpRetry.next.Before(next) {
		next = n.tcpRetry.next
	}
	if n.udp == nil && n.udpRetry.fails > 0 && n.udpRetry.fails < udpRetryFast && n.udpRetry.next.Before(next) {
		next = n.udpRetry.next
	}
	n.mu.Unlock()
	if d := next.Sub(now); d > time.Millisecond {
		return d
	}
	return time.Millisecond
}

// udpRetryFast is how many backoff retries a lost UDP socket gets before the periodic check takes
// over; a port held by another app is then retried every HealthInterval.
const udpRetryFast = 6

// checkTCP reopens a failed listener and probes a running one.
func (n *Node) checkTCP(now time.Time, periodic bool) {
	n.mu.Lock()
	if !n.running {
		n.mu.Unlock()
		return
	}
	l := n.tcp
	port := n.TCPPort()
	if l != nil {
		n.mu.Unlock()
		if !periodic {
			return
		}
		if err := n.probe(port); err != nil {
			n.mu.Lock()
			n.probeFails++
			fails := n.probeFails
			n.mu.Unlock()
			n.log.Warn().Str("error", errClass(err)).Int("tcp_port", port).Int("failures", fails).Msg("KDE Connect listener self-probe failed")
			if fails >= 2 {
				_ = l.Close() // the accept loop reports it and reopening follows
			}
			return
		}
		n.mu.Lock()
		recovered := n.probeFails > 0
		n.probeFails = 0
		n.mu.Unlock()
		if recovered {
			n.log.Info().Int("tcp_port", port).Msg("KDE Connect listener self-probe recovered")
		}
		return
	}
	if !n.tcpRetry.due(now) {
		n.mu.Unlock()
		return
	}
	n.mu.Unlock()
	host := ""
	network := "tcp"
	if n.opts.Loopback {
		host, network = "127.0.0.1", "tcp4"
	}
	next, err := n.listen(network, net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		next, err = n.listenTCP()
	}
	n.mu.Lock()
	if err != nil {
		wait := n.tcpRetry.failed(now, n.opts.RetryMin, n.opts.RetryMax)
		n.mu.Unlock()
		n.log.Warn().Str("error", errClass(err)).Dur("retry_in", wait).Msg("KDE Connect listener could not reopen")
		return
	}
	if !n.running {
		n.mu.Unlock()
		_ = next.Close()
		return
	}
	n.tcp = next
	newPort := next.Addr().(*net.TCPAddr).Port
	n.tcpPort.Store(int32(newPort))
	n.tcpRetry, n.probeFails = backoff{}, 0
	n.wg.Add(1)
	go n.acceptLoop(next)
	n.mu.Unlock()
	n.log.Info().Int("tcp_port", newPort).Bool("port_changed", newPort != port).Msg("KDE Connect listener reopened")
	n.Announce()
}

// checkUDP binds the discovery socket again when it was lost or taken at start.
func (n *Node) checkUDP(now time.Time, periodic bool) {
	n.mu.Lock()
	if !n.running || n.udp != nil || !n.udpRetry.due(now) || n.udpRetry.fails >= udpRetryFast && !periodic {
		n.mu.Unlock()
		return
	}
	n.mu.Unlock()
	pc, err := n.listenUDP()
	n.mu.Lock()
	if err != nil {
		wait := n.udpRetry.failed(now, n.opts.RetryMin, n.opts.RetryMax)
		fails := n.udpRetry.fails
		n.mu.Unlock()
		if fails <= udpRetryFast {
			n.log.Warn().Str("error", errClass(err)).Dur("retry_in", wait).Msg("KDE Connect discovery socket could not rebind")
		}
		return
	}
	if !n.running {
		n.mu.Unlock()
		_ = pc.Close()
		return
	}
	retried := n.udpRetry.fails > 0
	n.udp = pc
	n.udpRetry = backoff{}
	n.wg.Add(1)
	go n.udpLoop(pc)
	n.mu.Unlock()
	n.log.Info().Bool("after_failures", retried).Msg("KDE Connect discovery socket bound")
	n.Announce()
}

// checkInterfaces announces again when the interfaces or their addresses change.
func (n *Node) checkInterfaces() {
	key := n.networkKey()
	n.mu.Lock()
	changed := n.running && key != n.netKey
	n.netKey = key
	n.mu.Unlock()
	if changed {
		n.log.Info().Bool("has_network", key != "").Msg("KDE Connect network changed; announcing again")
		n.Announce()
	}
}
