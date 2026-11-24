package localmx

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// ErrNoReadReceipts is returned when the chat's network has no read receipts.
var ErrNoReadReceipts = errors.New("this network does not support read receipts")

// SendReadReceipt sends the owner's read receipt for eventID to the network now and returns the
// connector's answer. It is the user's explicit "Send read receipt": unlike ReadReceiptEvent, which
// goes through bridgev2's portal queue where a failure is only logged, the caller learns whether it
// went out. ts is the message's time, used when bridgev2 does not know the event.
//
// It does what bridgev2's own Matrix receipt handling does, with one difference: when the network
// already counts the chat read up to this message, the receipt is sent again for this message
// rather than skipped, since the user asked for it.
func SendReadReceipt(ctx context.Context, portal *bridgev2.Portal, eventID id.EventID, ts time.Time) error {
	if portal == nil {
		return errors.New("this chat is not bridged")
	}
	br := portal.Bridge
	owner, err := br.GetUserByMXID(ctx, OwnerMXID)
	if err != nil {
		return err
	}
	login, up, err := portal.FindPreferredLogin(ctx, owner, false)
	if err != nil {
		if errors.Is(err, bridgev2.ErrNotLoggedIn) {
			return errors.New("the account is not connected")
		}
		return err
	} else if login == nil || login.Client == nil {
		return errors.New("the account is not connected")
	}
	rr, ok := login.Client.(bridgev2.ReadReceiptHandlingNetworkAPI)
	if !ok {
		return ErrNoReadReceipts
	}
	evt := &bridgev2.MatrixReadReceipt{
		Portal:  portal,
		EventID: eventID,
		Receipt: event.ReadReceipt{Timestamp: time.Now()},
	}
	if evt.ExactMessage, err = br.DB.Message.GetPartByMXID(ctx, eventID); err != nil {
		return fmt.Errorf("find the message: %w", err)
	}
	if evt.ExactMessage != nil {
		evt.ReadUpTo = evt.ExactMessage.Timestamp
	} else {
		evt.ReadUpTo = ts
	}
	if up != nil && up.LastRead.Before(evt.ReadUpTo) {
		evt.LastRead = up.LastRead
	}
	if err = rr.HandleMatrixReadReceipt(ctx, evt); err != nil {
		return err
	}
	if up == nil {
		up = database.UserPortalFor(login.UserLogin, portal.PortalKey)
	} else {
		up = up.CopyWithoutValues()
	}
	up.LastRead = evt.ReadUpTo
	if err = br.DB.UserPortal.Put(ctx, up); err != nil {
		zerolog.Ctx(ctx).Err(err).Msg("Failed to save the read position after a read receipt")
	}
	if br.DisappearLoop != nil && portal.MXID != "" {
		br.DisappearLoop.StartAllBefore(ctx, portal.MXID, evt.ReadUpTo)
	}
	return nil
}
