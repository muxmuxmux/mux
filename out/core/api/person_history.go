package api

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"most/core/localmx"
	"most/core/people"
	"most/core/sources"
	"most/core/store"
)

type personHistoryResult struct {
	Supported bool `json:"supported"`
	More      bool `json:"more"`
	MoreMail  bool `json:"more_mail"`
	Failures  int  `json:"failures"`
	Busy      bool `json:"busy"`
}

type personHistoryRequest struct {
	PersonID  int64  `json:"person_id"`
	ProfileID string `json:"profile_id"`
	Mode      string `json:"mode"`
	BeforeTS  int64  `json:"before_ts"`
	BeforeID  int64  `json:"before_id"`
	Empty     bool   `json:"empty"`
}

func (c *Core) personOnDemandAllowed(ctx context.Context, p personHistoryRequest) bool {
	return ctx.Err() == nil && p.PersonID > 0 && p.ProfileID != "" && !c.receiptPolicy().Incognito &&
		c.checkCompareProfile(ctx, p.ProfileID) == nil
}

func (c *Core) handlePersonHistory(ctx context.Context, raw json.RawMessage) (personHistoryResult, error) {
	p, err := parse[personHistoryRequest](raw)
	if err != nil || !c.personOnDemandAllowed(ctx, p) {
		return personHistoryResult{}, err
	}
	if p.Mode == "" {
		p.Mode = "initial"
	}
	if p.Mode != "initial" && p.Mode != "earlier" && p.Mode != "retry" ||
		p.Mode != "initial" && (p.Empty && (p.BeforeTS != 0 || p.BeforeID != 0) || !p.Empty && (p.BeforeTS <= 0 || p.BeforeID == 0)) {
		return personHistoryResult{}, errors.New("invalid person history frontier")
	}
	owner, err := c.reads.ArchivePersonScope(ctx, p.PersonID)
	if err != nil || owner != "" {
		return personHistoryResult{}, err
	}
	person, err := c.people.Person(ctx, p.PersonID)
	if err != nil || person == nil || person.IsSelf {
		return personHistoryResult{}, err
	}
	c.historyMu.Lock()
	if c.historyRunning {
		c.historyMu.Unlock()
		return personHistoryResult{Busy: true}, nil
	}
	c.historyRunning = true
	c.historyMu.Unlock()
	defer func() {
		c.historyMu.Lock()
		c.historyRunning = false
		c.historyMu.Unlock()
		c.wakeReminderLoop()
	}()
	ctx, cancel := context.WithTimeout(ctx, 38*time.Second)
	defer cancel()
	if p.Mode != "initial" && !p.Empty {
		rows, err := c.reads.ScopedPersonTimeline(ctx, p.PersonID, p.ProfileID, store.TimelineQuery{
			AfterTS: p.BeforeTS, AfterID: p.BeforeID, AfterIDSet: true, Limit: 1,
		})
		if err != nil {
			return personHistoryResult{}, err
		}
		if len(rows) != 1 || rows[0].TS != p.BeforeTS || rows[0].CursorID != p.BeforeID {
			return personHistoryResult{}, errors.New("person history frontier is no longer in this profile")
		}
	}
	var result personHistoryResult
	c.pullPersonChatHistory(ctx, p, person, &result)
	c.pullPersonMailHistory(ctx, p, person, &result)
	if ctx.Err() == context.DeadlineExceeded {
		result.Failures++
	}
	return result, nil
}

func (c *Core) pullPersonChatHistory(ctx context.Context, p personHistoryRequest, person *people.PersonDetail, result *personHistoryResult) {
	for _, ch := range person.Channels {
		if !c.personOnDemandAllowed(ctx, p) {
			return
		}
		if ch.Kind != "dm" || ch.ArchiveReadOnly || ch.Request || !supportsOlderHistory(ch.Network) {
			continue
		}
		account, err := c.reads.GetAccount(ctx, ch.AccountID)
		if err != nil || account == nil || account.Network != ch.Network || account.State != sources.StateConnected {
			continue
		}
		guard := func() bool {
			current, err := c.reads.GetAccount(ctx, account.ID)
			return err == nil && current != nil && current.CreatedTS == account.CreatedTS &&
				current.LoginID == account.LoginID && current.Network == account.Network &&
				current.State == sources.StateConnected && c.personHistoryChatAllowed(ctx, p, ch.Conversation)
		}
		if !guard() {
			continue
		}
		oldest, err := c.reads.OldestPersonHistoryItem(ctx, ch.ID)
		if err != nil {
			result.Failures++
			continue
		}
		key := personHistoryKey(p, account, []string{"chat", ch.NativeID})
		c.checkPersonHistoryRoute(ctx, p, account.ID, key, oldest, false, guard, result, func() (bool, error) {
			page, done := context.WithTimeout(ctx, 8*time.Second)
			defer done()
			status, err := c.pullAccountHistoryPage(localmx.WithOlderHistoryGuard(page, guard), account, ch.ID, 0, true)
			return status == accountHistoryExhausted, err
		})
	}
}

func (c *Core) personHistoryChatAllowed(ctx context.Context, p personHistoryRequest, expected *store.Conversation) bool {
	if !c.personOnDemandAllowed(ctx, p) {
		return false
	}
	cv, err := c.reads.AccountHistoryConversation(ctx, expected.AccountID, expected.ID)
	if err != nil || cv == nil || cv.NativeID != expected.NativeID || cv.Kind != "dm" || cv.ArchiveReadOnly || cv.Request ||
		cv.ThreadPersonID == nil || *cv.ThreadPersonID != p.PersonID || cv.ThreadKind != "person" {
		return false
	}
	membership, err := c.reads.LoadMembership(ctx)
	if err != nil || !membership.In(cv, p.ProfileID) {
		return false
	}
	prefs, err := c.reads.Prefs(ctx, historyScope)
	return err == nil && historyState(prefs, cv.AccountID).effective(historySettings(prefs)) != "off"
}

func (c *Core) personHistoryEmails(ctx context.Context, person *people.PersonDetail, profile string, allowed map[string]bool, all bool) (map[string]bool, error) {
	addresses, err := c.directPersonAddresses(ctx, person, profile, allowed, all)
	if err != nil {
		return nil, err
	}
	emails := map[string]bool{}
	for _, address := range addresses {
		if address.kind == directEmail {
			emails[address.value] = true
		}
	}
	return emails, nil
}

func (c *Core) pullPersonMailHistory(ctx context.Context, p personHistoryRequest, person *people.PersonDetail, result *personHistoryResult) {
	allowed, all, err := c.reads.ProfileAccounts(ctx, p.ProfileID)
	if err != nil {
		return
	}
	emails, err := c.personHistoryEmails(ctx, person, p.ProfileID, allowed, all)
	if err != nil || len(emails) == 0 {
		return
	}
	addresses := make([]string, 0, len(emails))
	for address := range emails {
		addresses = append(addresses, address)
	}
	slices.Sort(addresses)
	accounts, err := c.reads.ListAccounts(ctx)
	if err != nil {
		return
	}
	for _, account := range accounts {
		if !c.personOnDemandAllowed(ctx, p) {
			return
		}
		if (!all && !allowed[account.ID]) || !isEmailNetwork(account.Network) || account.State != sources.StateConnected {
			continue
		}
		mail := c.gmailByID(account.ID)
		if mail == nil || !mail.HasHistory() {
			continue
		}
		guard := func() bool {
			if !c.personOnDemandAllowed(ctx, p) || c.gmailByID(account.ID) != mail {
				return false
			}
			currentAccount, err := c.reads.GetAccount(ctx, account.ID)
			if err != nil || currentAccount == nil || currentAccount.CreatedTS != account.CreatedTS ||
				currentAccount.Network != account.Network || currentAccount.State != sources.StateConnected {
				return false
			}
			allowed, all, err := c.reads.ProfileAccounts(ctx, p.ProfileID)
			if err != nil || !all && !allowed[account.ID] {
				return false
			}
			current, err := c.people.Person(ctx, p.PersonID)
			if err != nil || current == nil || current.IsSelf {
				return false
			}
			currentEmails, err := c.personHistoryEmails(ctx, current, p.ProfileID, allowed, all)
			return err == nil && maps.Equal(currentEmails, emails)
		}
		oldest, err := c.reads.OldestPersonMailHistory(ctx, p.PersonID, p.ProfileID, account.ID)
		if err != nil {
			result.Failures++
			continue
		}
		key := personHistoryKey(p, account, append([]string{"mail"}, addresses...))
		c.checkPersonHistoryRoute(ctx, p, account.ID, key, oldest, true, guard, result, func() (bool, error) {
			page, done := context.WithTimeout(ctx, 14*time.Second)
			defer done()
			more, err := mail.PullContactHistory(page, addresses, guard)
			return !more, err
		})
	}
}
