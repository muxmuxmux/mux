package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

type muxAIEndpointCertificate struct {
	Origin         string `json:"origin"`
	SHA256         string `json:"sha256"`
	ReplacesSHA256 string `json:"replaces_sha256,omitempty"`
}

type muxAIEndpointTrust struct {
	Origin string `json:"origin"`
	DER    []byte `json:"der"`
}

type muxAIEndpointCertificateRequired struct{ certificate *muxAIEndpointCertificate }

func (*muxAIEndpointCertificateRequired) Error() string {
	return "Approve this endpoint's HTTPS certificate in Accounts and models"
}

var (
	errMuxAICertificateInvalid = errors.New("The endpoint's HTTPS certificate could not be verified for this host")
	errMuxAICertificateChanged = errors.New("The authorized HTTPS certificate changed")
	errMuxAICertificateReview  = errors.New("The saved HTTPS certificate could not be verified. Use Test in Edit endpoint to review a replacement")
	errMuxAICertificateChecked = errors.New("HTTPS certificate check complete")
)

func muxAIHTTPSOrigin(base string) (string, string) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return "", ""
	}
	name := strings.ToLower(u.Hostname())
	host := name
	if strings.Contains(name, ":") {
		host = "[" + name + "]"
	}
	if port := u.Port(); port != "" && port != "443" {
		host = net.JoinHostPort(name, port)
	}
	return "https://" + host, name
}

func (t *muxAIEndpointTrust) certificate() *muxAIEndpointCertificate {
	if t == nil {
		return nil
	}
	hash := sha256.Sum256(t.DER)
	return &muxAIEndpointCertificate{Origin: t.Origin, SHA256: hex.EncodeToString(hash[:])}
}

func muxAIEndpointCertificateFromError(base string, err error, pinned bool) (*muxAIEndpointTrust, error) {
	var verification *tls.CertificateVerificationError
	if errors.Is(err, errMuxAICertificateChanged) {
		return nil, errMuxAICertificateChanged
	}
	if !errors.As(err, &verification) {
		return nil, nil
	}
	if pinned {
		return nil, errMuxAICertificateReview
	}
	var unknown x509.UnknownAuthorityError
	origin, host := muxAIHTTPSOrigin(base)
	if origin == "" || !errors.As(verification.Err, &unknown) || len(verification.UnverifiedCertificates) == 0 {
		return nil, errMuxAICertificateInvalid
	}
	leaf := verification.UnverifiedCertificates[0]
	if !bytes.Equal(leaf.RawIssuer, leaf.RawSubject) ||
		leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) != nil {
		return nil, errMuxAICertificateInvalid
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: roots}); err != nil {
		return nil, errMuxAICertificateInvalid
	}
	return &muxAIEndpointTrust{Origin: origin, DER: leaf.Raw}, nil
}

func muxAIEndpointModelError(base string, trust *muxAIEndpointTrust, err error) error {
	candidate, verifyErr := muxAIEndpointCertificateFromError(base, err, trust != nil)
	if verifyErr != nil {
		return verifyErr
	}
	if candidate != nil {
		return &muxAIEndpointCertificateRequired{certificate: candidate.certificate()}
	}
	return nil
}

func muxAIEndpointTransport(base string, trust *muxAIEndpointTrust) (*http.Transport, error) {
	defaultTransport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("The endpoint's HTTPS transport is unavailable")
	}
	transport := defaultTransport.Clone()
	if trust == nil {
		return transport, nil
	}
	origin, _ := muxAIHTTPSOrigin(base)
	if origin == "" || origin != trust.Origin {
		return nil, errMuxAICertificateInvalid
	}
	leaf, err := x509.ParseCertificate(trust.DER)
	if err != nil {
		return nil, errMuxAICertificateInvalid
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, VerifyConnection: func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 || !bytes.Equal(cs.PeerCertificates[0].Raw, leaf.Raw) {
			return errMuxAICertificateChanged
		}
		return nil
	}}
	return transport, nil
}

func muxAIEndpointTLSClient(base string, trust *muxAIEndpointTrust, timeout time.Duration) (*http.Client, error) {
	client := muxAIEndpointClient(timeout)
	if trust != nil {
		transport, err := muxAIEndpointTransport(base, trust)
		if err != nil {
			return nil, err
		}
		client.Transport = transport
	}
	return client, nil
}

// The probe uses the normal transport and proxy selection. Completing the handshake always
// aborts this connection before sending the HTTP request.
func checkMuxAIEndpointCertificate(ctx context.Context, base string, trust *muxAIEndpointTrust) (*muxAIEndpointTrust, error) {
	origin, _ := muxAIHTTPSOrigin(base)
	if origin == "" {
		return nil, nil
	}
	transport, err := muxAIEndpointTransport(base, trust)
	if err != nil {
		return nil, err
	}
	defer transport.CloseIdleConnections()
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{}
	}
	verify := transport.TLSClientConfig.VerifyConnection
	transport.TLSClientConfig.VerifyConnection = func(cs tls.ConnectionState) error {
		if verify != nil {
			if err := verify(cs); err != nil {
				return err
			}
		}
		return errMuxAICertificateChecked
	}
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodHead, origin, nil)
	if err != nil {
		return nil, errMuxAICertificateInvalid
	}
	response, err := transport.RoundTrip(req)
	if response != nil {
		response.Body.Close()
	}
	return muxAIEndpointCertificateFromError(base, err, trust != nil)
}

func approveMuxAIEndpointCertificate(ctx context.Context, base string, cert *muxAIEndpointCertificate) (*muxAIEndpointTrust, error) {
	if cert == nil {
		return nil, nil
	}
	origin, _ := muxAIHTTPSOrigin(base)
	if origin == "" || origin != cert.Origin {
		return nil, errMuxAICertificateInvalid
	}
	trust, err := checkMuxAIEndpointCertificate(ctx, base, nil)
	if err != nil {
		return nil, err
	}
	got := trust.certificate()
	if got == nil || got.Origin != cert.Origin || got.SHA256 != cert.SHA256 {
		return nil, errMuxAICertificateChanged
	}
	return trust, nil
}

func muxAIEndpointReplacementMatches(previous *muxAIEndpointTrust, cert *muxAIEndpointCertificate) bool {
	expected := ""
	if old := previous.certificate(); old != nil {
		expected = old.SHA256
	}
	return cert.ReplacesSHA256 == expected
}

func (c *Core) muxAIEndpointCertificate(id, base string) (*muxAIEndpointCertificate, error) {
	var trust *muxAIEndpointTrust
	if id != "" {
		providers, _ := c.muxAIProviders()
		i := slices.IndexFunc(providers, func(p muxAIProvider) bool { return p.ID == id && p.Kind == "endpoint" })
		if i < 0 {
			return nil, errors.New("no such OpenAI-compatible endpoint")
		}
		p := providers[i]
		if base == "" {
			base = p.BaseURL
		}
		if origin, _ := muxAIHTTPSOrigin(base); p.endpointTrust != nil && origin == p.endpointTrust.Origin {
			trust = p.endpointTrust
		}
	}
	base, err := validEndpointURL(base)
	if err != nil {
		return nil, err
	}
	candidate, err := checkMuxAIEndpointCertificate(c.ctx, base, trust)
	return candidate.certificate(), err
}

func (c *Core) trustMuxAIEndpointCertificate(id string, cert *muxAIEndpointCertificate) error {
	if cert == nil || cert.ReplacesSHA256 != "" {
		return errMuxAICertificateInvalid
	}
	providers, _ := c.muxAIProviders()
	i := slices.IndexFunc(providers, func(p muxAIProvider) bool { return p.ID == id && p.Kind == "endpoint" })
	if i < 0 {
		return errors.New("no such OpenAI-compatible endpoint")
	}
	p := providers[i]
	if p.endpointTrust != nil {
		return errMuxAICertificateChanged
	}
	trust, err := approveMuxAIEndpointCertificate(c.ctx, p.BaseURL, cert)
	if err != nil {
		return err
	}
	c.muxai.providersMu.Lock()
	defer c.muxai.providersMu.Unlock()
	if providers, _, err = c.muxAIProvidersForEditLocked(); err != nil {
		return err
	}
	i = slices.IndexFunc(providers, func(current muxAIProvider) bool {
		return current.ID == p.ID && current.Kind == "endpoint" && current.BaseURL == p.BaseURL && current.endpointTrust == nil
	})
	if i < 0 {
		return errMuxAICertificateChanged
	}
	providers[i].endpointTrust = trust
	return c.saveMuxAIProviders(providers)
}
