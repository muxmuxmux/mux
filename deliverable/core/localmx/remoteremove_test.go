package localmx

import (
	"context"
	"testing"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/bridgev2/simplevent"
)

// TestRemoteMessageRemove: a message the network deleted is shown deleted. bridgev2 sends the
// redaction with the redacted part as its meta, so the redaction must not take the message's ID.
func TestRemoteMessageRemove(t *testing.T) {
	ctx := context.Background()
	fb := startFakeBridge(t)
	room := fb.dm(t, "msg1", "soon gone")
	key := networkid.PortalKey{ID: "alice", Receiver: fb.login.ID}
	res := fb.br.QueueRemoteEvent(fb.login, &simplevent.MessageRemove{
		EventMeta: simplevent.EventMeta{
			Type: bridgev2.RemoteEventMessageRemove, PortalKey: key,
			Sender: bridgev2.EventSender{Sender: "alice"}, Timestamp: time.Now(),
		},
		TargetMessage: "msg1",
	})
	if res.Error != nil {
		t.Fatal(res.Error)
	}
	convID, _, _ := fb.st.ConversationIDByNativeID(ctx, string(room))
	msgEvt := string(DeterministicEventID(room, key, "msg1", ""))
	waitFor(t, "the message shown deleted", func() bool {
		items, _ := fb.st.ListItems(ctx, convID, 0, 10)
		for _, it := range items {
			if it.NativeID == msgEvt {
				return it.Redacted
			}
		}
		return false
	})
}
