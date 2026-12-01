package localsend

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestLocalSendVerificationWire(t *testing.T) {
	ctx := context.Background()
	bus := NewMemoryBus()
	alice := startPeer(t, 0, "Alice", bus, nil)
	var received atomic.Int32
	bob := startPeer(t, 1, "Bob", bus, func(o *Options) {
		o.RequireCertificate = func(_ context.Context, fp string) (bool, error) {
			return SameFingerprint(fp, alice.Fingerprint()), nil
		}
		o.VerificationRequest = func(_ context.Context, req VerificationRequest) error {
			if req.Sender != alice.Fingerprint() || req.Alias != "Alice" || req.Receiver != o.Identity.Fingerprint() {
				return errors.New("request reached the wrong identity")
			}
			received.Add(1)
			return nil
		}
	})
	stock := startPeer(t, 2, "Charlie", bus, nil)

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		withoutCertificate := httptest.NewRecorder()
		bob.handler().ServeHTTP(withoutCertificate, httptest.NewRequest(method, verificationPath, nil))
		if withoutCertificate.Code != http.StatusForbidden {
			t.Fatalf("verification without client certificate: HTTP %d", withoutCertificate.Code)
		}
	}

	claim, err := json.Marshal(prepareUploadRequest{
		Info:  Info{Fingerprint: alice.Fingerprint()},
		Files: map[string]FileMeta{"one": {ID: "one", FileName: "one.txt", Size: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	forgedOffer := httptest.NewRecorder()
	bob.handler().ServeHTTP(forgedOffer, httptest.NewRequest(http.MethodPost, apiPrefix+"prepare-upload", bytes.NewReader(claim)))
	if forgedOffer.Code != http.StatusForbidden {
		t.Fatalf("a verified fingerprint was accepted without its certificate: HTTP %d", forgedOffer.Code)
	}

	request, err := alice.RequestVerification(ctx, bob.self())
	if err != nil || request.Receiver != bob.Fingerprint() || received.Load() != 1 {
		t.Fatalf("valid request: received %d, error %v", received.Load(), err)
	}
	if _, err = alice.RequestVerification(ctx, stock.self()); !errors.Is(err, ErrVerificationUnsupported) {
		t.Fatalf("stock LocalSend verification error: %v", err)
	}
	insecure := bob.self()
	insecure.Protocol = "http"
	if _, err = alice.VerificationAlias(ctx, insecure); !errors.Is(err, ErrVerificationUnsupported) {
		t.Fatalf("insecure alias proof error: %v", err)
	}
	wrongDevice := bob.self()
	wrongDevice.Fingerprint = stock.Fingerprint()
	if _, err = alice.RequestVerification(ctx, wrongDevice); !errors.Is(err, ErrFingerprint) {
		t.Fatalf("pinned receiver error: %v", err)
	}

	post := func(name string, request VerificationRequest, modify func(*signedVerificationRequest), sender *testPeer, want int) {
		t.Helper()
		digest := request.digest()
		key := alice.cert.PrivateKey.(*rsa.PrivateKey)
		signature, err := rsa.SignPSS(rand.Reader, key, crypto.SHA256, digest[:], &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
		if err != nil {
			t.Fatal(err)
		}
		wire := signedVerificationRequest{VerificationRequest: request, Signature: signature}
		if modify != nil {
			modify(&wire)
		}
		raw, err := json.Marshal(wire)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := sender.verificationCall(ctx, bob.self(), http.MethodPost, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s: got %d, want %d", name, resp.StatusCode, want)
		}
	}
	wrongTarget := request
	wrongTarget.Receiver = stock.Fingerprint()
	post("wrong target", wrongTarget, nil, alice, http.StatusBadRequest)
	post("altered envelope", request, func(v *signedVerificationRequest) { v.Alias = "Tampered" }, alice, http.StatusForbidden)
	post("wrong sender certificate", request, nil, stock, http.StatusBadRequest)
	expired := request
	expired.Issued -= int64(verificationLifetime/time.Second) * 2
	expired.Expires -= int64(verificationLifetime/time.Second) * 2
	post("expired", expired, nil, alice, http.StatusBadRequest)
	if got := received.Load(); got != 1 {
		t.Fatalf("%d requests reached the receiver", got)
	}
}
