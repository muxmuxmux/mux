package networks

import (
	"sync/atomic"
	"time"

	"maunium.net/go/mautrix/bridgev2"
)

// CallEvent is a call signal that a connector does not turn into a message itself, such as
// WhatsApp's CallTerminate (chat-networks.md, "Incoming calls").
type CallEvent struct {
	Network string
	Login   *bridgev2.UserLogin
	Kind    string // "accept", "reject" or "terminate"
	CallID  string
	Reason  string
	TS      time.Time
}

var callHandler atomic.Pointer[func(CallEvent)]

// SetCallHandler registers the function that receives call signals.
func SetCallHandler(fn func(CallEvent)) { callHandler.Store(&fn) }

func emitCall(e CallEvent) {
	if fn := callHandler.Load(); fn != nil {
		(*fn)(e)
	}
}
