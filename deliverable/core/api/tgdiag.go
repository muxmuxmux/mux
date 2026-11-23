package api

import (
	"bytes"
	"fmt"
	"sync/atomic"
	"time"
)

// Telegram connection diagnostics (apps.md, "Background connection"). gotd reports why its
// connection died only at debug level, which the log drops unless the debug switch is on. The
// Telegram bridge logger therefore passes gotd's debug lines to the log writer, which keeps a few of
// them (connection death and restarts) at info, adds how long ago the last pong came and what the
// phone was doing, and drops the rest without writing them.

// tgPromoted are the gotd messages written at info.
var tgPromoted = [][]byte{
	[]byte(`"message":"Connection dead"`),
	[]byte(`"message":"Read loop done"`),
	[]byte(`"message":"Triggering restart"`),
	[]byte(`"message":"Restart triggered"`),
	[]byte(`"message":"Retrying connection initialization"`),
}

var (
	tgNetworkField = []byte(`"network":"telegram"`)
	tgPongMessage  = []byte(`"message":"Pong"`)
	tgIdleMessage  = []byte(`"message":"No updates"`)
)

type tgDiag struct {
	lastPong     atomic.Int64 // unix ms
	lastActivity atomic.Int64 // unix ms of the last gotd line other than pongs and idle reads
	device       func() *DeviceState
}

// filter handles a line below the log's level. It returns the line to write, or nil to drop it.
func (d *tgDiag) filter(p []byte) []byte {
	if d == nil || !bytes.Contains(p, tgNetworkField) {
		return nil
	}
	now := time.Now().UnixMilli()
	if bytes.Contains(p, tgPongMessage) {
		d.lastPong.Store(now)
		return nil
	}
	promoted := false
	for _, m := range tgPromoted {
		if bytes.Contains(p, m) {
			promoted = true
			break
		}
	}
	if !promoted {
		if !bytes.Contains(p, tgIdleMessage) {
			d.lastActivity.Store(now)
		}
		return nil
	}
	return d.annotate(p, now)
}

func (d *tgDiag) annotate(p []byte, now int64) []byte {
	out := bytes.Replace(p, []byte(`"level":"trace"`), []byte(`"level":"info"`), 1)
	out = bytes.Replace(out, []byte(`"level":"debug"`), []byte(`"level":"info"`), 1)
	end := bytes.LastIndexByte(out, '}')
	if end < 0 {
		return out
	}
	var extra bytes.Buffer
	extra.WriteString(`,"diag":"telegram_connection"`)
	if t := d.lastPong.Load(); t > 0 {
		fmt.Fprintf(&extra, `,"since_last_pong_ms":%d`, now-t)
	}
	if t := d.lastActivity.Load(); t > 0 {
		fmt.Fprintf(&extra, `,"since_last_activity_ms":%d`, now-t)
	}
	if d.device != nil {
		if st := d.device(); st != nil {
			fmt.Fprintf(&extra, `,"screen_on":%t,"idle":%t,"power_save":%t,"charging":%t,"network_type":%q`,
				st.ScreenOn, st.Idle, st.PowerSave, st.Charging, st.Network)
		}
	}
	res := make([]byte, 0, len(out)+extra.Len())
	res = append(res, out[:end]...)
	res = append(res, extra.Bytes()...)
	return append(res, out[end:]...)
}
