package api

import (
	"bytes"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/rs/zerolog"
)

func TestTelegramDiagKeepsConnectionDeath(t *testing.T) {
	var out bytes.Buffer
	var minLevel atomic.Int32
	minLevel.Store(int32(zerolog.InfoLevel))
	diag := &tgDiag{device: func() *DeviceState { return &DeviceState{ScreenOn: false, Network: "wifi"} }}
	log := zerolog.New(&levelWriter{w: &out, min: &minLevel, tg: diag}).Level(zerolog.TraceLevel)
	tg := log.With().Str("network", "telegram").Logger()
	tg.Trace().Msg("Pong")
	tg.Trace().Str("payload", "x").Msg("Request completed")
	tg.Trace().Str("error", "read: EOF").Int("dc_id", 4).Msg("Connection dead")
	wa := log.With().Str("network", "whatsapp").Logger()
	wa.Trace().Msg("Connection dead")

	lines := bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n"))
	if len(lines) != 1 {
		t.Fatalf("want only the Telegram connection death, got %d lines:\n%s", len(lines), out.String())
	}
	var m map[string]any
	if err := json.Unmarshal(lines[0], &m); err != nil {
		t.Fatal(err)
	}
	if m["level"] != "info" || m["error"] != "read: EOF" || m["screen_on"] != false || m["network_type"] != "wifi" {
		t.Errorf("line = %v", m)
	}
	if _, ok := m["since_last_pong_ms"]; !ok {
		t.Errorf("no time since the last pong: %v", m)
	}
}
