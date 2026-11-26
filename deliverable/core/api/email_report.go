package api

import (
	"encoding/json"
	"errors"
	"slices"

	"most/core/logos"
	"most/core/people"
	"most/core/sources/gmail"
	"most/core/store"
)

const (
	reportUnsubscribe = "unsubscribe"
	reportMute        = "mute"
	reportArchive     = gmail.ActionArchive
	reportSpam        = gmail.ActionSpam
)

type emailReportRequest struct {
	ConversationID    int64    `json:"conversation_id"`
	ItemID            int64    `json:"item_id"`
	AccountID         string   `json:"account_id"`
	Actions           []string `json:"actions"`
	UnsubscribeMethod string   `json:"unsubscribe_method"`
	Confirmed         bool     `json:"confirmed"`
}

type emailReportOptions struct {
	Mute                bool         `json:"mute"`
	Archive             bool         `json:"archive"`
	Spam                bool         `json:"spam"`
	SpamIncludesArchive bool         `json:"spam_includes_archive"`
	Unsubscribe         *unsubSender `json:"unsubscribe,omitempty"`
}

type emailReportResult struct {
	Action  string `json:"action"`
	Status  string `json:"status"`
	Detail  string `json:"detail,omitempty"`
	OpenURL string `json:"open_url,omitempty"`
}

type emailReportTarget struct {
	Options emailReportOptions
	Item    *store.Item
	Account *gmail.Account
}

func (c *Core) emailReportTarget(p emailReportRequest) (*emailReportTarget, error) {
	it, err := c.Store.GetItem(c.ctx, p.ItemID)
	if err != nil {
		return nil, err
	}
	if it == nil || it.Kind != "email" || it.AccountID != p.AccountID || it.ConversationID != p.ConversationID {
		return nil, errors.New("the selected email is unavailable")
	}
	conv, err := c.Store.GetConversation(c.ctx, it.ConversationID)
	if err != nil {
		return nil, err
	}
	if conv == nil || conv.Kind != "email_thread" || conv.AccountID != it.AccountID || !isEmailNetwork(conv.Network) {
		return nil, errors.New("the selected email's source is unavailable")
	}
	payload, err := gmail.DecodePayload(it.Payload)
	if err != nil {
		return nil, errors.New("the stored email is unavailable")
	}
	target := &emailReportTarget{Item: it, Account: c.gmailAccount(conv)}
	target.Options.Mute = !conv.Muted
	if target.Account != nil {
		actions := target.Account.ReportMailActions(it, payload)
		target.Options.Archive = actions.Archive
		target.Options.Spam = actions.Spam
		target.Options.SpamIncludesArchive = actions.SpamIncludesArchive
	}
	address := people.NormalizeEmail(payload.From.Addr)
	if it.FromMe || address == "" {
		return target, nil
	}
	record, err := c.Store.UnsubscribedSender(c.ctx, address)
	if err != nil {
		return nil, err
	}
	if record != nil {
		return target, nil
	}
	domain := logos.DomainOf(address)
	sender := &unsubSender{Address: address, Domain: logos.OrgDomain(domain)}
	if sender.Domain == "" {
		sender.Domain = domain
	}
	if err = c.prepareUnsubscribe(c.ctx, sender, it); err != nil {
		return nil, err
	}
	if sender.Method != "" && (sender.Method != gmail.UnsubMailto || target.Account != nil && target.Account.CanSend()) {
		target.Options.Unsubscribe = sender
	}
	return target, nil
}

func (c *Core) handleEmailReport(method string, params json.RawMessage) (any, error) {
	p, err := parse[emailReportRequest](params)
	if err != nil {
		return nil, err
	}
	if method == "email.report.options" {
		target, err := c.emailReportTarget(p)
		if err != nil {
			return nil, err
		}
		return target.Options, nil
	}
	if !p.Confirmed || len(p.Actions) == 0 {
		return nil, errors.New("select and confirm the email actions before applying")
	}
	selected := map[string]bool{}
	for _, action := range p.Actions {
		switch action {
		case reportUnsubscribe, reportMute, reportArchive, reportSpam:
			selected[action] = true
		default:
			return nil, errors.New("unsupported email report action")
		}
	}

	// Serialize confirmation on this core. A double application sees the completed provider/local
	// state instead of starting another request from the old message state.
	c.emailReportMu.Lock()
	defer c.emailReportMu.Unlock()
	target, err := c.emailReportTarget(p)
	if err != nil {
		return nil, err
	}
	results := []emailReportResult{}
	if selected[reportUnsubscribe] {
		results = append(results, c.applyReportUnsubscribe(target.Options.Unsubscribe, p.UnsubscribeMethod))
	}
	if selected[reportMute] {
		result := emailReportResult{Action: reportMute, Status: "done"}
		if err := c.Store.SetConversationMuted(c.ctx, p.ConversationID, true); err != nil {
			result.Status, result.Detail = "failed", "could not mute this thread in most"
		} else {
			(*sink)(c).ConversationChanged(c.ctx, p.ConversationID)
		}
		results = append(results, result)
	}
	archiveIncluded := selected[reportSpam] && target.Options.SpamIncludesArchive
	if selected[reportSpam] {
		result := c.applyReportMailbox(target, reportSpam)
		results = append(results, result)
		if archiveIncluded && selected[reportArchive] {
			result.Action = reportArchive
			if result.Status == "done" {
				result.Detail = "included in the move to Spam"
			}
			results = append(results, result)
		}
	}
	if selected[reportArchive] && !archiveIncluded {
		results = append(results, c.applyReportMailbox(target, reportArchive))
	}
	return map[string]any{"results": results}, nil
}

func (c *Core) applyReportUnsubscribe(sender *unsubSender, reviewedMethod string) emailReportResult {
	result := emailReportResult{Action: reportUnsubscribe}
	if sender == nil || sender.Method != reviewedMethod {
		result.Status, result.Detail = "failed", "the unsubscribe option changed; reopen Report"
		return result
	}
	url, err := c.requestUnsubscribe(c.ctx, sender)
	if err != nil {
		// A POST or mail transmission can reach its destination even if its response gets lost.
		result.Status, result.Detail = "uncertain", "the unsubscribe was not confirmed"
		return result
	}
	if err := c.Store.SetUnsubscribed(c.ctx, sender.Address, sender.AccountID, sender.Method, c.now().UnixMilli(), false); err != nil {
		result.Status, result.Detail = "uncertain", "the unsubscribe could not be recorded"
		return result
	}
	result.Status, result.OpenURL = "done", url
	if url != "" {
		result.Status = "browser"
	}
	return result
}

func (c *Core) applyReportMailbox(target *emailReportTarget, action string) emailReportResult {
	result := emailReportResult{Action: action}
	if target.Account == nil || !slices.Contains(target.Account.Actions(), action) ||
		(action == reportSpam && !target.Options.Spam) || (action == reportArchive && !target.Options.Archive) {
		result.Status, result.Detail = "failed", "this email action is no longer available"
		return result
	}
	applied, err := target.Account.ApplyReportMailAction(c.ctx, target.Item, action)
	switch {
	case applied:
		result.Status = "done"
	case errors.Is(err, gmail.ErrReportMailUnconfirmed):
		result.Status = "uncertain"
	default:
		result.Status = "failed"
	}
	if err != nil {
		result.Detail = err.Error()
	}
	return result
}
