//go:build !no_telegram

package networks

import (
	"reflect"
	"testing"

	telegram "go.mau.fi/mautrix-telegram/pkg/connector"
	gotd "go.mau.fi/mautrix-telegram/pkg/gotd/telegram"
)

// TestTelegramKeepalive checks that gotd's own ping loop never sends ping_delay_disconnect, which
// would make Telegram close the socket while the phone sleeps (chat-networks.md, "Telegram keepalive").
func TestTelegramKeepalive(t *testing.T) {
	s := &Settings{}
	s.Telegram.APIID, s.Telegram.APIHash = 12345, "0123456789abcdef0123456789abcdef"
	conn, err := newTelegram(s)
	if err != nil {
		t.Fatal(err)
	}
	cfg := conn.(*telegram.TelegramConnector).Config
	if cfg.Ping.IntervalSeconds < 365*24*60*60 {
		t.Fatalf("gotd pings every %d s; it must effectively never send ping_delay_disconnect", cfg.Ping.IntervalSeconds)
	}
	// disconnect_delay is an MTProto int: interval + timeout must fit in 32 bits.
	if delay := cfg.Ping.IntervalSeconds + cfg.Ping.TimeoutSeconds; delay > 1<<31-1 {
		t.Fatalf("disconnect_delay %d overflows", delay)
	}
}

// TestTelegramClientField guards the reflection in gotdClient against an upstream rename.
func TestTelegramClientField(t *testing.T) {
	f, ok := reflect.TypeOf(telegram.TelegramClient{}).FieldByName("client")
	if !ok || f.Type != reflect.TypeOf((*gotd.Client)(nil)) {
		t.Fatalf("TelegramClient.client is %v (found %v); update gotdClient", f.Type, ok)
	}
	if gotdClient(&telegram.TelegramClient{}) != nil {
		t.Fatal("a client without a gotd client should give nil")
	}
}
