package api

import (
	"net"
	"sync/atomic"
	"testing"

	"most/core/logos"
	"most/core/logos/logostest"
	"most/core/store"
)

// A BIMI record's logo and certificate addresses come from the sender's own DNS. One that names
// this device is never fetched: the lookup uses only public HTTPS hosts (sender-logos.md "BIMI").
func TestSenderLogoBIMINeverFetchesFromThisDevice(t *testing.T) {
	c, _ := newBareCore(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	// A connection is counted before it is closed, so a fetch that reached the listener has been
	// counted by the time its TLS handshake fails and the lookup returns.
	var reached atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			reached.Add(1)
			conn.Close()
		}
	}()
	local := "https://" + listener.Addr().String()
	dns := &logostest.DNS{Records: map[string][]string{
		"default._bimi.bank.example": {"v=BIMI1; l=" + local + "/logo.svg; a=" + local + "/vmc.pem"},
		"_dmarc.bank.example":        {"v=DMARC1; p=reject"},
	}}
	c.logos.mu.Lock()
	c.logos.fetcher = &logos.Fetcher{DNS: dns} // the HTTP client is the core's own
	c.logos.mu.Unlock()

	c.lookUpLogo(c.ctx, "bank.example", store.LogoBIMI)

	got, err := c.Store.SenderLogo(c.ctx, "bank.example", store.LogoBIMI)
	if err != nil || got == nil || got.Status != store.LogoInvalid {
		t.Fatalf("the lookup of a record naming this device: %+v, %v", got, err)
	}
	if n := reached.Load(); n != 0 {
		t.Fatalf("%d connections reached this device for a BIMI record", n)
	}
}
