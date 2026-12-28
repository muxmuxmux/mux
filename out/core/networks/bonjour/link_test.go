package bonjour

import (
	"net"
	"sync"
	"testing"
)

// TestLinkChangesSettleOnTheLastLink hands over and takes away the Wi-Fi link at the same time,
// over and over: Bonjour never stays on without a link, nor off with one.
func TestLinkChangesSettleOnTheLastLink(t *testing.T) {
	e := startEnv(t)
	c := e.login(t, "Bob", "").Client.(*BonjourClient)
	link := &Link{IPv4: []net.IP{net.IPv4(127, 0, 0, 1)}}
	waitFor(t, "the account to connect", c.connected.Load)
	for range 200 {
		var wg sync.WaitGroup
		for _, l := range []*Link{link, nil} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				e.bc.SetLink(l)
			}()
		}
		wg.Wait()
		c.linkMu.Lock() // the account's own connect may still be settling
		has, runs := e.bc.currentLink() != nil, c.runtime() != nil
		c.linkMu.Unlock()
		if has != runs {
			t.Fatalf("has a link: %v, runs: %v", has, runs)
		}
	}
}
