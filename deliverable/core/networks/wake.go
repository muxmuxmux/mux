package networks

import (
	"context"

	"go.mau.fi/whatsmeow"
)

// WakeResult says what a wake check did for one login.
type WakeResult struct {
	Checked bool // a keepalive was sent
	Reset   bool // it went unanswered, so the connection was reset
}

// wakeWhatsmeow sends one keepalive on a whatsmeow connection and resets the connection when it
// goes unanswered. While the phone sleeps, whatsmeow's own keepalive timer does not run, so the
// server may have dropped the socket without the client noticing yet.
func wakeWhatsmeow(ctx context.Context, cli *whatsmeow.Client) WakeResult {
	if cli == nil || !cli.IsConnected() || !cli.IsLoggedIn() {
		return WakeResult{}
	}
	ok, _ := cli.DangerousInternals().SendKeepAlive(ctx)
	if ok || ctx.Err() != nil {
		return WakeResult{Checked: true}
	}
	cli.ResetConnection()
	return WakeResult{Checked: true, Reset: true}
}
