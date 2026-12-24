package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"most/core/muxai"
)

func fixtureMuxAIEndpointLeaf(t *testing.T, host net.IP, expires time.Time) *tls.Certificate {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     expires,
		IPAddresses:  []net.IP{host},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	raw, err := x509.CreateCertificate(rand.Reader, template, template, public, private)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{raw}, PrivateKey: private}
}

func TestMuxAIEndpointCertificateApprovalPinsModelListAndTurns(t *testing.T) {
	c, _ := newBareCore(t)
	const key = "fixture-endpoint-key"
	var delivered atomic.Int64
	var leaf atomic.Pointer[tls.Certificate]
	leaf.Store(fixtureMuxAIEndpointLeaf(t, net.IPv4(127, 0, 0, 1), time.Now().Add(time.Hour)))
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		delivered.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("verified request was missing its test credential")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"model-fixture"}]}`)
		case "/v1/chat/completions":
			fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"fixture\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	srv.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return &tls.Config{Certificates: []tls.Certificate{*leaf.Load()}}, nil
	}}
	srv.StartTLS()
	defer srv.Close()
	base := srv.URL + "/v1"
	approval := func(method string, params map[string]any) muxAIEndpointCertificate {
		t.Helper()
		var response struct {
			Certificate *muxAIEndpointCertificate `json:"certificate"`
		}
		raw := call(t, c, method, params)
		if err := json.Unmarshal(raw, &response); err != nil || response.Certificate == nil {
			t.Fatalf("%s did not challenge: %s, %v", method, raw, err)
		}
		cert := *response.Certificate
		if cert.Origin != srv.URL || len(cert.SHA256) != 64 || strings.Contains(string(raw), key) {
			t.Fatalf("invalid challenge: %s", raw)
		}
		return cert
	}
	probed := approval("muxai.endpoint_certificate", map[string]any{"base_url": base})
	challenged := approval("muxai.discover_models", map[string]any{"base_url": base, "key": key})
	if probed != challenged || delivered.Load() != 0 {
		t.Fatal("certificate checks sent an HTTP request or disagreed")
	}
	wrong := probed
	wrong.Origin = "https://127.0.0.1:1"
	if msg := muxAICallErr(t, c, "muxai.discover_models", map[string]any{"base_url": base, "key": key, "certificate": wrong}); msg == "" {
		t.Fatal("an approval for another origin was accepted")
	}
	tested := call(t, c, "muxai.discover_models", map[string]any{"base_url": base, "key": key, "certificate": probed})
	if !strings.Contains(string(tested), "model-fixture") || delivered.Load() != 1 {
		t.Fatalf("approved test did not list models: %s", tested)
	}
	if ps, _ := c.muxAIProviders(); len(ps) != 0 {
		t.Fatal("testing persisted a provider")
	}
	var provider muxAIProvider
	added := call(t, c, "muxai.add_endpoint", map[string]any{"base_url": base, "key": key, "certificate": probed})
	if err := json.Unmarshal(added, &provider); err != nil || provider.ID == "" ||
		strings.Contains(string(added), "endpoint_trust") || strings.Contains(string(added), key) {
		t.Fatalf("bad public provider response: %s, %v", added, err)
	}
	listed := call(t, c, "muxai.models", map[string]string{"id": provider.ID})
	if !strings.Contains(string(listed), "model-fixture") || delivered.Load() != 2 {
		t.Fatalf("saved trust did not list models: %s", listed)
	}
	ps, _ := c.muxAIProviders()
	adapter, err := c.muxAIEndpoint(ps[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = adapter.Stream(context.Background(), muxai.Request{Model: "model-fixture"}, func(muxai.Event) {}); err != nil {
		t.Fatal(err)
	}
	if delivered.Load() != 3 {
		t.Fatal("the model request did not use saved trust")
	}
	leaf.Store(fixtureMuxAIEndpointLeaf(t, net.IPv4(127, 0, 0, 1), time.Now().Add(time.Hour)))
	if msg := muxAICallErr(t, c, "muxai.models", map[string]string{"id": provider.ID}); !strings.Contains(msg, "certificate") {
		t.Fatalf("changed certificate failure = %q", msg)
	}
	if delivered.Load() != 3 {
		t.Fatal("a changed certificate received a request")
	}
	replacement := approval("muxai.discover_models", map[string]any{
		"base_url": base, "id": provider.ID, "key_action": "keep",
	})
	if replacement.ReplacesSHA256 != probed.SHA256 || replacement.SHA256 == probed.SHA256 || delivered.Load() != 3 {
		t.Fatal("the editor did not offer the distinct replacement without sending credentials")
	}
	call(t, c, "muxai.discover_models", map[string]any{
		"base_url": base, "id": provider.ID, "key_action": "keep", "certificate": replacement,
	})
	if msg := muxAICallErr(t, c, "muxai.models", map[string]string{"id": provider.ID}); !strings.Contains(msg, "certificate") || delivered.Load() != 4 {
		t.Fatal("Test changed the stored certificate")
	}
	call(t, c, "muxai.update_endpoint", map[string]any{
		"base_url": base, "id": provider.ID, "key_action": "keep", "certificate": replacement,
	})
	call(t, c, "muxai.models", map[string]string{"id": provider.ID})
	if delivered.Load() != 5 {
		t.Fatal("a deliberately saved replacement did not reach the endpoint")
	}
}

func TestMuxAIEndpointRejectsExpiredOrMismatchedCertificate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ip      net.IP
		expires time.Time
	}{
		{"wrong host", net.IPv4(127, 0, 0, 2), time.Now().Add(time.Hour)},
		{"expired", net.IPv4(127, 0, 0, 1), time.Now().Add(-time.Minute)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Error("certificate verification did not prevent HTTP bytes")
			}))
			srv.TLS = &tls.Config{Certificates: []tls.Certificate{*fixtureMuxAIEndpointLeaf(t, tc.ip, tc.expires)}}
			srv.StartTLS()
			defer srv.Close()
			got, err := checkMuxAIEndpointCertificate(context.Background(), srv.URL, nil)
			if got != nil || err == nil {
				t.Fatalf("invalid certificate produced a challenge: %v, %v", got, err)
			}
		})
	}
}

func TestMuxAIEndpointTestUsesUnsavedEditKeyAction(t *testing.T) {
	c, _ := newBareCore(t)
	const keep = "fixture-saved-key"
	const replacement = "fixture-draft-key"
	headers := make(chan string, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers <- r.Header.Get("Authorization")
		fmt.Fprint(w, `{"data":[{"id":"fixture-model"}]}`)
	}))
	defer srv.Close()
	var provider muxAIProvider
	raw := call(t, c, "muxai.add_endpoint", map[string]string{"base_url": "http://old.example.invalid/v1", "key": keep})
	if err := json.Unmarshal(raw, &provider); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ action, key, want string }{
		{"keep", "", "Bearer " + keep}, {"replace", replacement, "Bearer " + replacement}, {"remove", "", ""},
	} {
		raw = call(t, c, "muxai.discover_models", map[string]string{
			"id": provider.ID, "base_url": srv.URL, "key_action": tc.action, "key": tc.key,
		})
		if !strings.Contains(string(raw), "fixture-model") {
			t.Fatalf("test list: %s", raw)
		}
		select {
		case got := <-headers:
			if got != tc.want {
				t.Fatalf("%s used an unexpected credential", tc.action)
			}
		default:
			t.Fatalf("%s did not reach the endpoint", tc.action)
		}
	}
	providers, _ := c.muxAIProviders()
	if len(providers) != 1 || providers[0].BaseURL != provider.BaseURL || providers[0].Model != provider.Model {
		t.Fatal("Test persisted draft edits")
	}
	if key, err := c.secrets.Get(provider.endpointKey()); err != nil || key != keep {
		t.Fatal("Test replaced the saved credential")
	}
}

func TestMuxAIEndpointTestReportsHostRejection(t *testing.T) {
	c, _ := newBareCore(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Invalid Host header", http.StatusForbidden)
	}))
	defer srv.Close()
	msg := muxAICallErr(t, c, "muxai.discover_models", map[string]string{"base_url": srv.URL})
	if !strings.Contains(msg, "HTTP 403") || !strings.Contains(msg, "Invalid Host header") ||
		!strings.Contains(msg, "server rejected this hostname") {
		t.Fatalf("host rejection lost its actionable reason: %q", msg)
	}
}
