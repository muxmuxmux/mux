package gmail

import (
	"context"
	"errors"
	"slices"

	"github.com/emersion/go-imap"

	"most/core/sources"
	"most/core/store"
)

// ReportArchive and ReportSpam change the selected message using its current source mailbox.
type ReportMailActions struct {
	Archive             bool
	Spam                bool
	SpamIncludesArchive bool
}

var ErrReportMailUnconfirmed = errors.New("the mail server did not confirm the change")

func (a *Account) ReportMailActions(item *store.Item, payload *Payload) ReportMailActions {
	if item == nil || item.Kind != "email" || item.AccountID != a.opts.AccountID || payload.UID == 0 {
		return ReportMailActions{}
	}
	a.mu.Lock()
	boxes, validity, state := a.mailboxes, a.uidValidity, a.lastState
	a.mu.Unlock()
	if boxes.all == "" || validity == 0 || payload.UIDValidity != validity || state != sources.StateConnected+"\x00" {
		return ReportMailActions{}
	}
	inInbox := slices.Contains(payload.Labels, inboxLabel)
	switch a.opts.Provider.Network {
	case Network:
		spam := !item.FromMe && boxes.junk != "" && boxes.move
		return ReportMailActions{Archive: inInbox, Spam: spam, SpamIncludesArchive: spam && inInbox}
	case OutlookProvider.Network:
		return ReportMailActions{Archive: inInbox && boxes.archive != "" && boxes.move}
	default:
		return ReportMailActions{}
	}
}

// ApplyReportMailAction confirms a single server command before updating the local message.
func (a *Account) ApplyReportMailAction(ctx context.Context, item *store.Item, action string) (applied bool, err error) {
	payload, err := DecodePayload(item.Payload)
	if err != nil {
		return false, errors.New("the stored email is unavailable")
	}
	options := a.ReportMailActions(item, payload)
	if (action != ActionArchive || !options.Archive) && (action != ActionSpam || !options.Spam) {
		return false, errors.New("this email action is no longer available")
	}
	ctx, cancel := context.WithTimeout(ctx, UnsubscribeTimeout)
	defer cancel()
	client, err := dialAccountIMAP(ctx, a.opts)
	if err != nil {
		return false, errors.New("could not connect to the receiving account")
	}
	defer client.Terminate()
	stop := context.AfterFunc(ctx, func() { _ = client.Terminate() })
	defer stop()
	client.Timeout = UnsubscribeTimeout
	if err = a.opts.Auth.LoginIMAP(client); err != nil {
		return false, errors.New("could not open the receiving account")
	}
	boxes, err := a.listMailboxes(client)
	if err != nil {
		return false, errors.New("could not verify the receiving mailbox")
	}
	mailbox, err := client.Select(boxes.all, false)
	if err != nil || mailbox.UidValidity != payload.UIDValidity {
		return false, errors.New("the receiving mailbox changed; refresh before applying")
	}
	set := new(imap.SeqSet)
	set.AddNum(payload.UID)
	match, err := client.UidSearch(&imap.SearchCriteria{Uid: set})
	if err != nil || !slices.Contains(match, payload.UID) {
		return false, errors.New("this email is no longer in the receiving mailbox")
	}
	if action == ActionArchive && a.opts.Provider.GmailExtensions {
		update := storeOp("archive", false, "X-GM-LABELS", inboxLabel)
		err = client.UidStore(set, update.item, update.values, nil)
	} else {
		dest := boxes.archive
		if action == ActionSpam {
			dest = boxes.junk
		}
		move, capErr := client.Support("MOVE")
		if capErr != nil || !move || dest == "" {
			return false, errors.New("the mail server does not offer this move")
		}
		// This never falls back to an EXPUNGE over the selected mailbox.
		err = client.UidMove(set, dest)
	}
	if err != nil {
		return false, ErrReportMailUnconfirmed
	}
	defer a.Kick()
	if err = a.finishReportMailAction(a.opts.Store, item, payload, action); err != nil {
		return true, errors.New("the server applied the change; the local copy will refresh")
	}
	return true, nil
}

func (a *Account) finishReportMailAction(st *store.Store, item *store.Item, reviewed *Payload, action string) error {
	// The server confirmed the command. Refresh locally even if the requesting view closed.
	ctx, cancel := context.WithTimeout(context.Background(), UnsubscribeTimeout)
	defer cancel()
	current, err := st.GetItem(ctx, item.ID)
	if err != nil || current == nil {
		return err
	}
	payload, err := DecodePayload(current.Payload)
	if err != nil {
		return err
	}
	if current.AccountID != item.AccountID || current.ConversationID != item.ConversationID ||
		payload.UID != reviewed.UID || payload.UIDValidity != reviewed.UIDValidity {
		return nil
	}
	if action == ActionSpam {
		if err = st.DeleteItem(ctx, item.ID); err != nil {
			return err
		}
		st.MarkThreadsDirty()
		if a.opts.Sink != nil {
			a.opts.Sink.ItemChanged(ctx, current.ConversationID, current.NativeID)
		}
	} else {
		payload.Labels = without(payload.Labels, inboxLabel)
		if !a.opts.Provider.GmailExtensions {
			// The local email remains accessible even though its old Inbox UID is gone.
			payload.UID, payload.UIDValidity = 0, 0
		}
		if err = a.savePayload(ctx, current, payload); err != nil {
			return err
		}
	}
	return a.finishConversations(ctx, map[int64]bool{item.ConversationID: true})
}
