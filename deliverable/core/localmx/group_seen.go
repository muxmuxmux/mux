package localmx

import (
	"context"

	"go.mau.fi/whatsmeow/types"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"
)

// ObserveGroupReadPosition records a provider-verified remote reader and target. Call it only
// with a receipt whose original provider message is proven, before any timestamp fallback.
func (c *Connector) ObserveGroupReadPosition(ctx context.Context, roomID id.RoomID, target id.EventID, reader networkid.UserID) {
	if target == "" || reader == "" {
		return
	}
	bridge, key, ok := ParseRoomID(roomID)
	if !ok || bridge != c.BridgeID || key.Receiver == "" || key.ID == "" {
		return
	}
	switch c.Network {
	case "whatsapp":
		jid, err := types.ParseJID(string(key.ID))
		if err != nil || jid.Server != types.GroupServer {
			return
		}
	case "matrix":
	default:
		return
	}
	convID, account, err := c.Store.ConversationIDByNativeID(ctx, string(roomID))
	if err == nil && convID != 0 && account == AccountID(bridge, key.Receiver) {
		var changed bool
		changed, err = c.Store.AdvanceGroupReadPosition(ctx, convID, account, OwnerMXID.String(), c.FormatGhostMXID(reader).String(), target.String())
		if changed && err == nil {
			c.Sink.GroupSeenChanged(ctx, convID)
		}
	}
	if err != nil && ctx.Err() == nil {
		c.Log.Warn().Err(err).Msg("Failed to save the group read position")
	}
}
