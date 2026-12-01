package localsend

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// Device is another LocalSend device heard on the network.
type Device struct {
	Fingerprint   string    `json:"fingerprint"`
	Alias         string    `json:"alias"`
	Model         string    `json:"model,omitempty"`
	Type          string    `json:"type"`
	IP            string    `json:"ip"`
	Port          int       `json:"port"`
	Protocol      string    `json:"protocol"`
	LastSeen      time.Time `json:"-"`
	Authenticated bool      `json:"-"`
}

func (d Device) baseURL() string { return d.origin() + apiPrefix }

func (d Device) origin() string {
	scheme := "https"
	if d.Protocol == "http" {
		scheme = "http"
	}
	return scheme + "://" + net.JoinHostPort(d.IP, strconv.Itoa(d.Port))
}

// Events is what the peer reports. The methods run on the peer's goroutines and must not block for
// long; Offer's decision comes back through Peer.Respond.
type Events interface {
	// DevicesChanged: a device was heard for the first time or changed its alias or address.
	DevicesChanged()
	// Offer: a device asks to send files; the user decides with Peer.Respond.
	Offer(o Offer)
	// OfferEnded: an offer or its transfer is over: "declined", "timeout", "cancelled", "done",
	// "failed" or "stopped".
	OfferEnded(offerID, reason string)
	// FileReceived hands over one complete, checked file. The handler owns path from then on.
	FileReceived(o Offer, f FileMeta, path string) error
	// TextReceived hands over one text message of an accepted offer.
	TextReceived(o Offer, f FileMeta, text string) error
}

// Offer is an incoming transfer waiting for the user's Accept.
type Offer struct {
	ID     string     `json:"id"`
	Device Device     `json:"device"`
	Files  []FileMeta `json:"files"`
	// Verified: the sender proved its fingerprint with its client certificate.
	Verified bool  `json:"verified"`
	Text     bool  `json:"text"`
	Size     int64 `json:"size"`
}

// Options configure a peer.
type Options struct {
	Identity    *Identity
	Alias       string
	DeviceModel string
	DeviceType  string
	// ListenAddr is the HTTPS server's address; empty is ":53317", falling back to any free port.
	ListenAddr string
	// Multicast carries announcements; nil joins the UDP group.
	Multicast Multicast
	// ScanHosts lists the addresses the HTTP fallback tries; nil is the device's own subnets.
	ScanHosts func() []string
	// ScanPort is the port the HTTP fallback tries; 0 is 53317.
	ScanPort int
	// PIN, when set, is required from senders.
	PIN string
	// TempFile creates the file an upload is written to.
	TempFile func() (*os.File, error)
	Events   Events
	// VerificationRequest records a certified Mux request. Nil disables the extension.
	VerificationRequest func(context.Context, VerificationRequest) error
	// RequireCertificate protects a fingerprint the user explicitly verified.
	RequireCertificate func(context.Context, string) (bool, error)
	Log                zerolog.Logger
	// OfferTimeout declines an unanswered offer; 0 is 2 minutes.
	OfferTimeout time.Duration
	// DeviceTTL is how long a device stays nearby after it was last heard; 0 is 5 minutes.
	DeviceTTL time.Duration
	// FallbackDelay is how long Refresh waits for multicast answers before the HTTP fallback; 0 is
	// 3 seconds.
	FallbackDelay time.Duration
}

// Limits of an incoming offer (localsend.md "Receiving").
const (
	MaxOfferFiles = 1000
	MaxOfferBytes = 4 << 30
	maxJSONBody   = 8 << 20
)

// Peer is one running LocalSend device.
type Peer struct {
	opt         Options
	fingerprint string
	cert        tls.Certificate
	log         zerolog.Logger

	mu      sync.Mutex
	alias   string
	devices map[string]*Device
	in      *inSession
	pins    map[string]int // wrong PIN tries per sender address

	ln       net.Listener
	srv      *http.Server
	mc       Multicast
	port     int
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	scanning bool
	stopped  bool
}

// NewPeer prepares a peer; Start runs it.
func NewPeer(opt Options) (*Peer, error) {
	cert, err := opt.Identity.TLS()
	if err != nil {
		return nil, err
	}
	if opt.DeviceType == "" {
		opt.DeviceType = "mobile"
	}
	if opt.OfferTimeout == 0 {
		opt.OfferTimeout = 2 * time.Minute
	}
	if opt.DeviceTTL == 0 {
		opt.DeviceTTL = 5 * time.Minute
	}
	if opt.FallbackDelay == 0 {
		opt.FallbackDelay = 3 * time.Second
	}
	if opt.ScanPort == 0 {
		opt.ScanPort = DefaultPort
	}
	if opt.TempFile == nil {
		opt.TempFile = func() (*os.File, error) { return os.CreateTemp("", "localsend-*") }
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Peer{opt: opt, fingerprint: opt.Identity.Fingerprint(), cert: cert, log: opt.Log, alias: cleanAlias(opt.Alias),
		devices: map[string]*Device{}, pins: map[string]int{}, ctx: ctx, cancel: cancel}, nil
}

// Fingerprint is this device's fingerprint.
func (p *Peer) Fingerprint() string { return p.fingerprint }

// Port is the port the server listens on, once started.
func (p *Peer) Port() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.port
}

// SetAlias changes the name announced from now on.
func (p *Peer) SetAlias(alias string) {
	p.mu.Lock()
	p.alias = cleanAlias(alias)
	p.mu.Unlock()
}

// Start listens for transfers and announcements, and announces this device once.
func (p *Peer) Start() error {
	addr := p.opt.ListenAddr
	if addr == "" {
		addr = ":" + strconv.Itoa(DefaultPort)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil && p.opt.ListenAddr == "" {
		// 53317 is taken (another LocalSend app); a free port is announced instead.
		ln, err = net.Listen("tcp", ":0")
	}
	if err != nil {
		return err
	}
	mc := p.opt.Multicast
	if mc == nil {
		// Without a network that takes multicast (no Wi-Fi yet), LocalSend still serves; Refresh
		// joins the group again later.
		if mc, err = ListenUDP(MulticastGroup, DefaultPort); err != nil {
			p.log.Warn().Err(err).Msg("LocalSend: no multicast; only the HTTP fallback finds devices")
			mc = nil
		}
	}
	srv := &http.Server{
		Handler:           p.handler(),
		ReadHeaderTimeout: 15 * time.Second,
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{p.cert},
			// A sender's certificate is asked for, not required: it proves the sender's fingerprint
			// when given (localsend.md "Device identity on the wire").
			ClientAuth: tls.RequestClientCert,
			MinVersion: tls.VersionTLS12,
		},
		ErrorLog: nil,
	}
	srv.SetKeepAlivesEnabled(true)
	p.mu.Lock()
	p.ln, p.srv, p.mc, p.port = ln, srv, mc, ln.Addr().(*net.TCPAddr).Port
	p.mu.Unlock()
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			p.log.Warn().Err(err).Msg("LocalSend server stopped")
		}
	}()
	if mc != nil {
		p.startListening(mc)
	}
	p.Announce()
	return nil
}

func (p *Peer) startListening(mc Multicast) {
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		p.listen(mc)
	}()
}

// rejoin joins the multicast group when Start could not (no network then).
func (p *Peer) rejoin() {
	p.mu.Lock()
	missing := p.mc == nil && p.opt.Multicast == nil && !p.stopped
	p.mu.Unlock()
	if !missing {
		return
	}
	mc, err := ListenUDP(MulticastGroup, DefaultPort)
	if err != nil {
		return
	}
	p.mu.Lock()
	if p.mc != nil || p.stopped {
		p.mu.Unlock()
		_ = mc.Close()
		return
	}
	p.mc = mc
	p.mu.Unlock()
	p.startListening(mc)
}

// Stop ends every transfer, stops listening and leaves the group.
func (p *Peer) Stop() {
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	p.stopped = true
	srv, mc, in := p.srv, p.mc, p.in
	p.in = nil
	p.mu.Unlock()
	p.cancel()
	if in != nil {
		in.end()
		p.opt.Events.OfferEnded(in.offer.ID, "stopped")
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
		_ = srv.Close()
	}
	if mc != nil {
		_ = mc.Close()
	}
	p.wg.Wait()
}

// info is this device's description; announce sets the multicast announcement flag.
func (p *Peer) info(announce *bool) Info {
	p.mu.Lock()
	alias, port := p.alias, p.port
	p.mu.Unlock()
	in := Info{Alias: alias, Version: ProtocolVersion, DeviceType: strp(p.opt.DeviceType), Fingerprint: p.fingerprint,
		Port: port, Protocol: "https", Announce: announce}
	if p.opt.DeviceModel != "" {
		in.DeviceModel = strp(p.opt.DeviceModel)
	}
	if announce != nil {
		in.Announcement = announce
	}
	return in
}

// Announce sends this device's announcement to the group, asking others to answer.
func (p *Peer) Announce() {
	p.mu.Lock()
	mc := p.mc
	p.mu.Unlock()
	if mc == nil {
		return
	}
	yes := true
	data, _ := json.Marshal(p.info(&yes))
	if err := mc.Send(data); err != nil {
		p.log.Debug().Err(err).Msg("LocalSend announcement not sent")
	}
}

// listen handles the group's announcements until it closes.
func (p *Peer) listen(mc Multicast) {
	for pkt := range mc.Packets() {
		var in Info
		if json.Unmarshal(pkt.Data, &in) != nil || in.Fingerprint == "" || SameFingerprint(in.Fingerprint, p.fingerprint) {
			continue
		}
		if pkt.From == nil || pkt.From.To4() == nil {
			continue
		}
		ip := pkt.From.String()
		port := in.Port
		if port <= 0 || port > 65535 {
			port = DefaultPort
		}
		protocol := in.Protocol
		if protocol != "http" {
			protocol = "https"
		}
		p.saw(Device{Fingerprint: in.Fingerprint, Alias: cleanAlias(in.Alias), Model: in.model(), Type: in.deviceType(),
			IP: ip, Port: port, Protocol: protocol})
		if in.wantsAnswer() {
			d := Device{Fingerprint: in.Fingerprint, IP: ip, Port: port, Protocol: protocol}
			p.wg.Add(1)
			go func() {
				defer p.wg.Done()
				p.answer(d)
			}()
		}
	}
}

// answer replies to an announcement: by HTTP register first, else by a multicast reply.
func (p *Peer) answer(d Device) {
	ctx, cancel := context.WithTimeout(p.ctx, 5*time.Second)
	defer cancel()
	if _, err := p.register(ctx, d.IP, d.Port, d.Protocol, d.Fingerprint); err == nil {
		return
	}
	p.mu.Lock()
	mc := p.mc
	p.mu.Unlock()
	if mc != nil && p.ctx.Err() == nil {
		no := false
		data, _ := json.Marshal(p.info(&no))
		_ = mc.Send(data)
	}
}

// saw records a device heard now.
func (p *Peer) saw(d Device) {
	if d.Fingerprint == "" || SameFingerprint(d.Fingerprint, p.fingerprint) {
		return
	}
	d.LastSeen = time.Now()
	key := normFP(d.Fingerprint)
	p.mu.Lock()
	old := p.devices[key]
	if old != nil && old.Authenticated && !d.Authenticated {
		p.mu.Unlock()
		return
	}
	if d.Alias == "" && old != nil {
		d.Alias = old.Alias
	}
	if d.Type == "" {
		d.Type = "desktop"
		if old != nil {
			d.Type = old.Type
		}
	}
	if d.Model == "" && old != nil {
		d.Model = old.Model
	}
	changed := old == nil || old.Authenticated != d.Authenticated || old.Alias != d.Alias || old.IP != d.IP || old.Port != d.Port ||
		time.Since(old.LastSeen) > p.opt.DeviceTTL
	p.devices[key] = &d
	p.mu.Unlock()
	if changed && p.opt.Events != nil {
		p.opt.Events.DevicesChanged()
	}
}

// Devices lists the devices heard recently, by alias.
func (p *Peer) Devices() []Device {
	p.mu.Lock()
	defer p.mu.Unlock()
	cutoff := time.Now().Add(-p.opt.DeviceTTL)
	var out []Device
	for _, d := range p.devices {
		if d.LastSeen.After(cutoff) {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Alias != out[j].Alias {
			return out[i].Alias < out[j].Alias
		}
		return out[i].Fingerprint < out[j].Fingerprint
	})
	return out
}

// Device returns a nearby device by fingerprint.
func (p *Peer) Device(fingerprint string) (Device, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d := p.devices[normFP(fingerprint)]
	if d == nil || time.Since(d.LastSeen) > p.opt.DeviceTTL {
		return Device{}, false
	}
	return *d, true
}

// Refresh announces again and, when no device answers in time, tries the HTTP fallback. It runs in
// the background; DevicesChanged reports what it finds.
func (p *Peer) Refresh() {
	p.mu.Lock()
	if p.scanning || p.stopped {
		p.mu.Unlock()
		return
	}
	p.scanning = true
	p.mu.Unlock()
	p.rejoin()
	p.Announce()
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer func() {
			p.mu.Lock()
			p.scanning = false
			p.mu.Unlock()
		}()
		select {
		case <-time.After(p.opt.FallbackDelay):
		case <-p.ctx.Done():
			return
		}
		if len(p.Devices()) == 0 {
			p.scan()
		}
	}()
}

// scan is the HTTP fallback: a register request to every candidate address.
func (p *Peer) scan() {
	hosts := []string(nil)
	if p.opt.ScanHosts != nil {
		hosts = p.opt.ScanHosts()
	} else {
		hosts = localSubnetHosts()
	}
	sem := make(chan struct{}, 32)
	var wg sync.WaitGroup
	for _, h := range hosts {
		if p.ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(host string) {
			defer wg.Done()
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(p.ctx, 2*time.Second)
			defer cancel()
			_, _ = p.register(ctx, host, p.opt.ScanPort, "https", "")
		}(h)
	}
	wg.Wait()
}

// localSubnetHosts lists every address of the device's IPv4 subnets, at most a /24 each, without
// its own addresses.
func localSubnetHosts() []string {
	var out []string
	seen := map[string]bool{}
	for _, ifi := range multicastInterfaces() {
		addrs, _ := ifi.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil {
				continue
			}
			own := n.IP.To4()
			seen[own.String()] = true
			base := own.Mask(net.CIDRMask(24, 32))
			ones, _ := n.Mask.Size()
			if ones > 24 {
				base = own.Mask(n.Mask)
			}
			size := 256
			if ones > 24 {
				size = 1 << (32 - ones)
			}
			for i := 1; i < size-1; i++ {
				ip := net.IPv4(base[0], base[1], base[2], base[3]+byte(i)).String()
				if !seen[ip] {
					seen[ip] = true
					out = append(out, ip)
				}
			}
		}
	}
	return out
}

// register sends this device's info to ip:port and records the device that answers. expect, when
// set, is the fingerprint the server's certificate must have.
func (p *Peer) register(ctx context.Context, ip string, port int, protocol, expect string) (Device, error) {
	body, _ := json.Marshal(p.info(nil))
	d := Device{IP: ip, Port: port, Protocol: protocol, Fingerprint: expect}
	client, got := p.client(d)
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.baseURL()+"register", bytes.NewReader(body))
	if err != nil {
		return Device{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return Device{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Device{}, fmt.Errorf("register: HTTP %d", resp.StatusCode)
	}
	var in Info
	if err = json.NewDecoder(io.LimitReader(resp.Body, maxJSONBody)).Decode(&in); err != nil {
		return Device{}, err
	}
	fp := *got
	if protocol == "http" {
		fp = in.Fingerprint
	}
	if fp == "" || SameFingerprint(fp, p.fingerprint) {
		return Device{}, errors.New("register: no fingerprint, or this device")
	}
	d = Device{Fingerprint: fp, Alias: cleanAlias(in.Alias), Model: in.model(), Type: in.deviceType(), IP: ip, Port: port, Protocol: protocol, Authenticated: protocol != "http"}
	p.saw(d)
	return d, nil
}

// ErrFingerprint: the server's certificate is not the device's.
var ErrFingerprint = errors.New("the device's certificate does not match its fingerprint")

// client is an HTTP client for one device. It presents this device's certificate, and checks the
// server's against d.Fingerprint when set; got receives the server's fingerprint.
func (p *Peer) client(d Device) (*http.Client, *string) {
	got := new(string)
	expect := d.Fingerprint
	cfg := &tls.Config{
		// Self-signed certificates: the fingerprint, not a CA, says who the server is.
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS12,
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return &p.cert, nil
		},
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return ErrFingerprint
			}
			fp := CertFingerprint(cs.PeerCertificates[0].Raw)
			*got = fp
			if expect != "" && !SameFingerprint(fp, expect) {
				return ErrFingerprint
			}
			return nil
		},
	}
	tr := &http.Transport{
		TLSClientConfig:     cfg,
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
		ForceAttemptHTTP2:   false,
	}
	return &http.Client{Transport: tr}, got
}

func normFP(fp string) string {
	b := []byte(fp)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}
