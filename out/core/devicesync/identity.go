package devicesync

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/netip"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	protocolVersion   = 1
	inviteLifetime    = 5 * time.Minute
	maxInviteLength   = 4096
	maxHostCandidates = 32
)

type inviteData struct {
	Version int    `json:"version"`
	Purpose string `json:"purpose,omitempty"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Expires int64  `json:"expires_at"`
	Token   []byte `json:"token"`
	Cert    []byte `json:"certificate"`
}

type Preview struct {
	Name        string `json:"name"`
	Address     string `json:"address"`
	Expires     int64  `json:"expires_at"`
	Fingerprint string `json:"fingerprint"`
	Purpose     string `json:"purpose,omitempty"`
}

type Invitation struct {
	Invite      string `json:"invite"`
	Expires     int64  `json:"expires_at"`
	Fingerprint string `json:"fingerprint"`
	Purpose     string `json:"purpose,omitempty"`
}

func fingerprint(cert *x509.Certificate) string {
	digest := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(digest[:])
}

func newIdentity() ([]byte, []byte, error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	if serial.Sign() == 0 {
		serial.SetInt64(1)
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Mux Device Sync"},
		NotBefore:             now.Add(-15 * time.Minute),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	cert, err := x509.CreateCertificate(rand.Reader, template, template, public, private)
	if err != nil {
		return nil, nil, err
	}
	return cert, private.Seed(), nil
}

func parseIdentity(der, seed []byte) (tls.Certificate, error) {
	cert, err := parsePeerCertificate(der)
	if err != nil || len(seed) != ed25519.SeedSize {
		return tls.Certificate{}, ErrUnavailable
	}
	key := ed25519.NewKeyFromSeed(seed)
	if !key.Public().(ed25519.PublicKey).Equal(cert.PublicKey) {
		return tls.Certificate{}, ErrUnavailable
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: cert}, nil
}

func parsePeerCertificate(der []byte) (*x509.Certificate, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil || cert.PublicKeyAlgorithm != x509.Ed25519 ||
		!bytes.Equal(cert.RawIssuer, cert.RawSubject) || !currentCertificate(cert) ||
		cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) != nil {
		return nil, ErrUntrusted
	}
	return cert, nil
}

func currentCertificate(cert *x509.Certificate) bool {
	now := time.Now()
	return !now.Before(cert.NotBefore) && now.Before(cert.NotAfter)
}

func encodeInvite(data inviteData, key ed25519.PrivateKey) (string, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	codec := base64.RawURLEncoding
	return codec.EncodeToString(raw) + "." + codec.EncodeToString(ed25519.Sign(key, raw)), nil
}

func decodeInvite(code string, allowLoopback bool) (inviteData, Preview, error) {
	code = strings.TrimSpace(code)
	payload, signature, found := strings.Cut(code, ".")
	if !found || len(code) > maxInviteLength {
		return inviteData{}, Preview{}, ErrInvalidInvite
	}
	codec := base64.RawURLEncoding.Strict()
	raw, err := codec.DecodeString(payload)
	if err != nil {
		return inviteData{}, Preview{}, ErrInvalidInvite
	}
	signatureBytes, err := codec.DecodeString(signature)
	if err != nil {
		return inviteData{}, Preview{}, ErrInvalidInvite
	}
	var data inviteData
	now := time.Now()
	if err := decodeJSON(bytes.NewReader(raw), &data); err != nil ||
		data.Version != protocolVersion || !validPurpose(data.Purpose) || !validName(data.Name) ||
		len(data.Token) != 32 || data.Expires <= now.Unix() ||
		data.Expires > now.Add(inviteLifetime+2*time.Minute).Unix() ||
		!validEndpoint(data.Address, allowLoopback) {
		return inviteData{}, Preview{}, ErrInvalidInvite
	}
	cert, err := parsePeerCertificate(data.Cert)
	if err != nil || !ed25519.Verify(cert.PublicKey.(ed25519.PublicKey), raw, signatureBytes) {
		return inviteData{}, Preview{}, ErrInvalidInvite
	}
	return data, Preview{data.Name, data.Address, data.Expires, fingerprint(cert), data.Purpose}, nil
}

func decodeJSON(r io.Reader, out any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	if len(raw) == 0 || raw[0] != '{' {
		return ErrInvalidResponse
	}
	if err := dec.Decode(new(json.RawMessage)); err != io.EOF {
		return ErrInvalidResponse
	}
	strict := json.NewDecoder(bytes.NewReader(raw))
	strict.DisallowUnknownFields()
	return strict.Decode(out)
}

func validName(name string) bool {
	if !utf8.ValidString(name) || strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 80 {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return false
		}
	}
	return true
}

var tailnetIPv4 = netip.MustParsePrefix("100.64.0.0/10")

func validIP(ip netip.Addr, allowLoopback bool) bool {
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	return ip.IsPrivate() || tailnetIPv4.Contains(ip) ||
		ip.Is4() && ip.IsLinkLocalUnicast() || allowLoopback && ip.IsLoopback()
}

func validEndpoint(endpoint string, allowLoopback bool) bool {
	address, err := netip.ParseAddrPort(endpoint)
	return err == nil && address.Port() != 0 && endpoint == address.String() &&
		validIP(address.Addr(), allowLoopback)
}

// SelectLocalCandidate checks ordered host hints against the same scope as an
// invitation endpoint. Binding a local port confirms ownership without network traffic.
// An empty result leaves automatic selection to the normal interface discovery path.
func SelectLocalCandidate(candidates []string) string {
	return selectLocalCandidate(candidates, canBindLocalIP)
}

func selectLocalCandidate(candidates []string, canBind func(netip.Addr) bool) string {
	for _, candidate := range candidates[:min(len(candidates), maxHostCandidates)] {
		ip, err := netip.ParseAddr(candidate)
		if err == nil && validIP(ip, false) && canBind(ip.Unmap()) {
			return ip.Unmap().String()
		}
	}
	return ""
}

func canBindLocalIP(ip netip.Addr) bool {
	listener, err := net.ListenTCP("tcp", net.TCPAddrFromAddrPort(netip.AddrPortFrom(ip, 0)))
	if err != nil {
		return false
	}
	_ = listener.Close()
	return true
}

func getLocalIP(requested, remote string, allowLoopback bool) (netip.Addr, error) {
	if requested != "" {
		ip, err := netip.ParseAddr(requested)
		if err != nil || !validIP(ip, allowLoopback) {
			return netip.Addr{}, ErrInvalidAddress
		}
		ip = ip.Unmap()
		if runtime.GOOS == "android" && canBindLocalIP(ip) {
			return ip, nil
		}
		for _, local := range localAddresses(allowLoopback) {
			if ip == local {
				return ip, nil
			}
		}
		return netip.Addr{}, ErrInvalidAddress
	}
	if remote != "" {
		// A connected UDP socket selects a route without sending a datagram.
		if conn, err := net.Dial("udp", remote); err == nil {
			local, ok := conn.LocalAddr().(*net.UDPAddr)
			_ = conn.Close()
			if ok {
				ip := local.AddrPort().Addr().Unmap()
				if validIP(ip, allowLoopback) {
					return ip, nil
				}
			}
		}
	}
	for _, local := range localAddresses(allowLoopback) {
		return local, nil
	}
	return netip.Addr{}, ErrInvalidAddress
}

func localAddresses(allowLoopback bool) []netip.Addr {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var preferred, other []netip.Addr
	for _, addr := range addresses {
		prefix, err := netip.ParsePrefix(addr.String())
		if err != nil {
			continue
		}
		ip := prefix.Addr().Unmap()
		if !validIP(ip, allowLoopback) {
			continue
		}
		if ip.Is4() && ip.IsPrivate() {
			preferred = append(preferred, ip)
		} else {
			other = append(other, ip)
		}
	}
	return append(preferred, other...)
}
