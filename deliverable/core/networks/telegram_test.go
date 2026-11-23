//go:build !no_telegram

package networks

import (
	"testing"

	telegram "go.mau.fi/mautrix-telegram/pkg/connector"
)

// TestTelegramKeepalive checks the ping settings that decide how long Telegram keeps a connection
// whose pings stopped because the phone sleeps (chat-networks.md, "Telegram keepalive").
func TestTelegramKeepalive(t *testing.T) {
	s := &Settings{}
	s.Telegram.APIID, s.Telegram.APIHash = 12345, "0123456789abcdef0123456789abcdef"
	conn, err := newTelegram(s)
	if err != nil {
		t.Fatal(err)
	}
	cfg := conn.(*telegram.TelegramConnector).Config
	if cfg.Ping.IntervalSeconds != 270 || cfg.Ping.TimeoutSeconds != 30 {
		t.Fatalf("ping = %d s every %d s, want 30 s every 270 s", cfg.Ping.TimeoutSeconds, cfg.Ping.IntervalSeconds)
	}
	if delay := cfg.Ping.IntervalSeconds + cfg.Ping.TimeoutSeconds; delay < 120 {
		t.Fatalf("disconnect_delay %d s would drop the connection during ordinary sleeps", delay)
	}
}
