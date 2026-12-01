package localsend

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	verificationPath     = "/api/mux/localsend/verification/v1"
	verificationContext  = "mux-localsend-verification-request-v1"
	verificationLifetime = 5 * time.Minute
	verificationSkew     = 15 * time.Second
	verificationTimeout  = 4 * time.Second
	verificationHeader   = "Mux-LocalSend-Verification"
)

var (
	ErrVerificationUnsupported     = errors.New("This device did not confirm support for Mux verification requests")
	ErrVerificationProbe           = errors.New("Could not check whether this device accepts Mux verification requests")
	ErrVerificationRateLimited     = errors.New("Too many LocalSend verification requests")
	ErrVerificationCertificateTime = errors.New("LocalSend device certificate is outside its validity period")
	ErrVerificationResponse        = errors.New("invalid LocalSend verification information")
)

// VerificationRequest binds a sender and exact receiver to a short-lived request.
type VerificationRequest struct {
	Sender   string `json:"sender"`
	Receiver string `json:"receiver"`
	Alias    string `json:"alias"`
	Nonce    string `json:"nonce"`
	Issued   int64  `json:"issued"`
	Expires  int64  `json:"expires"`
}

type signedVerificationRequest struct {
	VerificationRequest
	Signature []byte `json:"signature"`
}

func (v VerificationRequest) digest() [sha256.Size]byte {
	// A fixed domain and field order keep signatures specific to this request format.
	fields, _ := json.Marshal(v)
	return sha256.Sum256(append([]byte(verificationContext+"\x00"), fields...))
}

func verificationFingerprint(fp string) bool {
	b, err := hex.DecodeString(fp)
	return err == nil && len(b) == sha256.Size && fp == normFP(fp)
}

func (p *Peer) verificationCall(ctx context.Context, d Device, method string, body io.Reader) (*http.Response, error) {
	return p.verificationCallAt(ctx, d, method, verificationPath, body)
}

func (p *Peer) verificationCallAt(ctx context.Context, d Device, method, path string, body io.Reader) (*http.Response, error) {
	if d.Protocol != "https" || !verificationFingerprint(normFP(d.Fingerprint)) {
		return nil, ErrVerificationUnsupported
	}
	client, _ := p.client(d)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, method, d.origin()+path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return client.Do(req)
}

// VerificationSupported negotiates the extension through HTTPS pinned to the expected device.
func (p *Peer) VerificationSupported(ctx context.Context, d Device) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, verificationTimeout)
	defer cancel()
	resp, err := p.verificationCall(ctx, d, http.MethodGet, nil)
	if err != nil {
		if errors.Is(err, ErrVerificationUnsupported) {
			return false, nil
		}
		return false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return false, nil
	case http.StatusNoContent:
		if resp.Header.Get(verificationHeader) == "1" {
			return true, nil
		}
	}
	return false, &StatusError{Step: "verification capability", Code: resp.StatusCode}
}

// VerificationIdentity contains only the alias and fingerprint proved by HTTPS.
type VerificationIdentity struct {
	Alias       string
	Fingerprint string
}

// VerificationIdentity reads the peer's own alias and certificate through fresh pinned HTTPS.
func (p *Peer) VerificationIdentity(ctx context.Context, d Device) (VerificationIdentity, error) {
	ctx, cancel := context.WithTimeout(ctx, verificationTimeout)
	defer cancel()
	resp, err := p.verificationCallAt(ctx, d, http.MethodGet, apiPrefix+"info", nil)
	if err != nil {
		return VerificationIdentity{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return VerificationIdentity{}, &StatusError{Step: "verification info", Code: resp.StatusCode}
	}
	if resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		return VerificationIdentity{}, ErrVerificationResponse
	}
	cert := resp.TLS.PeerCertificates[0]
	now := time.Now()
	fp := CertFingerprint(cert.Raw)
	if !SameFingerprint(d.Fingerprint, fp) {
		return VerificationIdentity{}, ErrFingerprint
	}
	if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return VerificationIdentity{}, ErrVerificationCertificateTime
	}
	var info Info
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&info); err != nil {
		return VerificationIdentity{}, fmt.Errorf("%w: %w", ErrVerificationResponse, err)
	}
	alias := cleanAlias(info.Alias)
	if alias == "" {
		return VerificationIdentity{}, ErrVerificationResponse
	}
	return VerificationIdentity{Alias: alias, Fingerprint: fp}, nil
}

// RequestVerification confirms capability before sending a request to the same pinned identity.
func (p *Peer) RequestVerification(ctx context.Context, d Device) (VerificationRequest, error) {
	supported, err := p.VerificationSupported(ctx, d)
	if err != nil {
		if errors.Is(err, ErrFingerprint) {
			return VerificationRequest{}, ErrFingerprint
		}
		return VerificationRequest{}, ErrVerificationProbe
	}
	if !supported {
		return VerificationRequest{}, ErrVerificationUnsupported
	}
	key, ok := p.cert.PrivateKey.(*rsa.PrivateKey)
	if !ok {
		return VerificationRequest{}, errors.New("LocalSend verification needs an RSA identity")
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return VerificationRequest{}, err
	}
	now := time.Now()
	v := VerificationRequest{
		Sender: p.fingerprint, Receiver: normFP(d.Fingerprint), Alias: p.info(nil).Alias,
		Nonce: hex.EncodeToString(nonce), Issued: now.Unix(), Expires: now.Add(verificationLifetime).Unix(),
	}
	digest := v.digest()
	signature, err := rsa.SignPSS(rand.Reader, key, crypto.SHA256, digest[:], &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
	if err != nil {
		return VerificationRequest{}, err
	}
	wire, err := json.Marshal(signedVerificationRequest{VerificationRequest: v, Signature: signature})
	if err != nil {
		return VerificationRequest{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, verificationTimeout)
	defer cancel()
	resp, err := p.verificationCall(ctx, d, http.MethodPost, bytes.NewReader(wire))
	if err != nil {
		return VerificationRequest{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return VerificationRequest{}, ErrVerificationRateLimited
	}
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get(verificationHeader) != "1" {
		return VerificationRequest{}, &StatusError{Step: "verification request", Code: resp.StatusCode}
	}
	return v, nil
}

func (p *Peer) handleVerificationCapability(w http.ResponseWriter, r *http.Request) {
	fp, certified, ok := sender(r, "")
	if !ok || !certified || SameFingerprint(fp, p.fingerprint) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set(verificationHeader, "1")
	w.WriteHeader(http.StatusNoContent)
}

func (p *Peer) handleVerificationRequest(w http.ResponseWriter, r *http.Request) {
	fp, certified, ok := sender(r, "")
	if !ok || !certified || SameFingerprint(fp, p.fingerprint) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	key, ok := r.TLS.PeerCertificates[0].PublicKey.(*rsa.PublicKey)
	if !ok || key.N.BitLen() < 2048 || key.N.BitLen() > 4096 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	var signed signedVerificationRequest
	body := http.MaxBytesReader(w, r.Body, 4096)
	wire, err := io.ReadAll(body)
	if err != nil || json.Unmarshal(wire, &signed) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	v := signed.VerificationRequest
	nonce, err := hex.DecodeString(v.Nonce)
	now := time.Now()
	if v.Sender != fp || v.Receiver != p.fingerprint || v.Alias != cleanAlias(v.Alias) ||
		err != nil || len(nonce) != 16 || v.Nonce != hex.EncodeToString(nonce) ||
		v.Issued > now.Add(verificationSkew).Unix() || v.Expires <= now.Unix() ||
		v.Issued != v.Expires-int64(verificationLifetime/time.Second) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	digest := v.digest()
	if rsa.VerifyPSS(key, crypto.SHA256, digest[:], signed.Signature, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash}) != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if err := p.opt.VerificationRequest(r.Context(), v); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrVerificationRateLimited) {
			status = http.StatusTooManyRequests
		}
		w.WriteHeader(status)
		return
	}
	w.Header().Set(verificationHeader, "1")
	w.WriteHeader(http.StatusNoContent)
}
