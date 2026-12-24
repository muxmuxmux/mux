package gmail

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-message"
	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-message/textproto"

	"most/core/people"
)

const contactHistoryPage = 25
const contactHistoryCandidates = 100

type contactMailScopeKey struct{}

type contactMailScope struct {
	addresses map[string]bool
	allowed   func() bool
}

// Cursor skips already checked candidates without discarding newer exact matches still pending.
type contactMailCursor struct {
	Validity uint32 `json:"validity"`
	Below    uint32 `json:"below"`
}

func contactHistoryCursorKey(folder string, addresses map[string]bool) string {
	keys := make([]string, 0, len(addresses))
	for address := range addresses {
		keys = append(keys, address)
	}
	slices.Sort(keys)
	sum := sha256.Sum256([]byte(folder + "\x00" + strings.Join(keys, "\x00")))
	return "contact-history/" + hex.EncodeToString(sum[:])
}

var contactAddressSection = &imap.BodySectionName{
	BodyPartName: imap.BodyPartName{Specifier: imap.HeaderSpecifier, Fields: []string{"FROM", "TO", "CC"}},
	Peek:         true,
}

// PullContactHistory reads a bounded page of uncached one-to-one mail from the exact linked addresses.
// allowed revalidates the profile and the person/address link before reading and storing history.
func (a *Account) PullContactHistory(ctx context.Context, addresses []string, allowed func() bool) (more bool, err error) {
	if !a.HasHistory() || !allowed() {
		return false, nil
	}
	scope := contactMailScope{addresses: make(map[string]bool, len(addresses)), allowed: allowed}
	for _, address := range addresses {
		if address = people.NormalizeEmail(address); address != "" && !a.isMe(address) {
			scope.addresses[address] = true
		}
	}
	if len(scope.addresses) == 0 {
		return false, errors.New("contact history has no eligible peer address")
	}
	c, boxes, close, err := a.openReportSession(ctx)
	if err != nil {
		return false, err
	}
	defer close()
	touched := map[int64]bool{}
	defer func() {
		// A later folder or message can fail after another one committed.
		if len(touched) > 0 {
			finalize, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			if finishErr := a.finishConversations(finalize, touched); err == nil {
				err = finishErr
			}
		}
	}()
	ctx = context.WithValue(ctx, contactMailScopeKey{}, scope)
	folders := []string{boxes.all}
	if !a.opts.Provider.GmailExtensions && boxes.sent != "" && boxes.sent != boxes.all {
		folders = append(folders, boxes.sent)
	}
	for _, folder := range folders {
		if !allowed() {
			return more, errors.New("contact history access changed")
		}
		remaining, err := a.pullContactFolder(ctx, c, folder, folder != boxes.all, scope, touched)
		if err != nil {
			return more, err
		}
		more = more || remaining
	}
	return more, nil
}

func (a *Account) pullContactFolder(ctx context.Context, c *client.Client, folder string, sent bool, scope contactMailScope, touched map[int64]bool) (bool, error) {
	mb, err := c.Select(folder, true)
	if err != nil {
		return false, err
	}
	if mb.UidValidity == 0 || !scope.allowed() {
		return false, errors.New("contact history mailbox coverage could not be verified")
	}
	uids, err := c.UidSearch(contactHistoryCriteria(scope.addresses))
	if err != nil {
		return false, err
	}
	known, err := a.contactHistoryUIDs(ctx, folder, mb.UidValidity, sent)
	if err != nil {
		return false, err
	}
	key := contactHistoryCursorKey(folder, scope.addresses)
	var cursor contactMailCursor
	if _, err := a.opts.Store.SourceStateJSON(ctx, a.opts.AccountID, key, &cursor); err != nil {
		return false, err
	}
	if cursor.Validity != mb.UidValidity {
		cursor = contactMailCursor{Validity: mb.UidValidity}
	}
	uids = slices.DeleteFunc(uids, func(uid uint32) bool {
		return uid == 0 || known[uid] || cursor.Below > 0 && uid >= cursor.Below
	})
	slices.Sort(uids)
	uids = slices.Compact(uids)
	slices.Reverse(uids)
	if !scope.allowed() {
		return false, errors.New("contact history access changed")
	}
	if len(uids) == 0 {
		return false, nil
	}
	candidates := uids[:min(len(uids), contactHistoryCandidates)]
	older := len(uids) > len(candidates)
	advance := func() error {
		if !older || !scope.allowed() {
			return nil
		}
		cursor.Below = candidates[len(candidates)-1]
		return a.opts.Store.SetSourceStateJSON(ctx, a.opts.AccountID, key, cursor)
	}
	matched, err := a.contactHistoryMatches(ctx, c, candidates, scope)
	if err != nil || !scope.allowed() {
		return older, err
	}
	if len(matched) == 0 {
		return older, advance()
	}
	selected := matched[:min(len(matched), contactHistoryPage)]
	set := new(imap.SeqSet)
	set.AddNum(selected...)
	label := inboxLabel
	if sent {
		label = `\Sent`
	}
	metas, err := fetchMeta(c, a.metaFetch(label), true, set)
	if err != nil || !scope.allowed() {
		return false, err
	}
	seen := map[uint32]bool{}
	metas = slices.DeleteFunc(metas, func(m *meta) bool {
		if !set.Contains(m.uid) || seen[m.uid] {
			return true
		}
		seen[m.uid] = true
		if hasFlag(m.flags, imap.DraftFlag) || hasFlag(m.labels, `\Draft`) {
			return true
		}
		m.sentCopy = sent
		return false
	})
	fresh := metas[:0]
	for _, m := range metas {
		it, err := a.opts.Store.ItemByNativeID(ctx, a.incomingNativeID(m, m.messageID, mb.UidValidity))
		if err != nil {
			return false, err
		}
		if it == nil {
			fresh = append(fresh, m)
		}
	}
	failures, err := a.storeNew(ctx, c, fresh, true, mb.UidValidity, touched, nil)
	a.warnFailures(failures)
	complete := len(seen) == len(selected)
	if err == nil && (len(failures) != 0 || !complete) {
		err = errors.New("contact history page was incomplete")
	}
	if err == nil && len(matched) <= contactHistoryPage {
		err = advance()
	}
	return len(matched) > contactHistoryPage || older || !complete, err
}

func contactHistoryCriteria(addresses map[string]bool) *imap.SearchCriteria {
	var predicates []*imap.SearchCriteria
	for address := range addresses {
		for _, header := range []string{"From", "To", "Cc"} {
			predicates = append(predicates, &imap.SearchCriteria{Header: map[string][]string{header: {address}}})
		}
	}
	var or func([]*imap.SearchCriteria) *imap.SearchCriteria
	or = func(p []*imap.SearchCriteria) *imap.SearchCriteria {
		if len(p) == 1 {
			return p[0]
		}
		mid := len(p) / 2
		return &imap.SearchCriteria{Or: [][2]*imap.SearchCriteria{{or(p[:mid]), or(p[mid:])}}}
	}
	return or(predicates)
}

// Compare parsed addresses, since an IMAP HEADER query matches substrings and names too.
func (a *Account) contactHistoryMatches(ctx context.Context, c *client.Client, uids []uint32, scope contactMailScope) ([]uint32, error) {
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	messages := make(chan *imap.Message)
	done := make(chan error, 1)
	go func() {
		done <- c.UidFetch(set, []imap.FetchItem{imap.FetchUid, contactAddressSection.FetchItem()}, messages)
	}()
	var matches []uint32
	checked := make(map[uint32]bool, len(uids))
	for m := range messages {
		if !set.Contains(m.Uid) || ctx.Err() != nil {
			continue
		}
		if body := m.GetBody(contactAddressSection); body != nil {
			h, err := textproto.ReadHeader(bufio.NewReader(body))
			if err == nil {
				checked[m.Uid] = true
				header := mail.Header{Header: message.Header{Header: h}}
				if contactMailMatches(a.isMe, scope.addresses, addressList(header, "From"), addressList(header, "To"), addressList(header, "Cc")) {
					matches = append(matches, m.Uid)
				}
			}
		}
	}
	slices.Sort(matches)
	matches = slices.Compact(matches)
	slices.Reverse(matches)
	if err := <-done; err != nil {
		return nil, err
	}
	if len(checked) != len(uids) {
		return nil, errors.New("contact history headers were incomplete")
	}
	return matches, nil
}

func contactMailMatches(self func(string) bool, peers map[string]bool, from, to, cc []Address) bool {
	if len(from) != 1 {
		return false
	}
	outgoing := self(from[0].Addr)
	if !outgoing && !peers[people.NormalizeEmail(from[0].Addr)] {
		return false
	}
	matched := false
	for _, addresses := range [][]Address{to, cc} {
		for _, address := range addresses {
			if self(address.Addr) {
				matched = matched || !outgoing
			} else if peers[people.NormalizeEmail(address.Addr)] {
				matched = matched || outgoing
			} else {
				return false
			}
		}
	}
	return matched
}

func (a *Account) contactHistoryUIDs(ctx context.Context, folder string, validity uint32, sent bool) (map[uint32]bool, error) {
	rows, err := a.opts.Store.DB.QueryContext(ctx, `SELECT CAST(COALESCE(json_extract(payload, '$.attachment_source.uid'), json_extract(payload, '$.uid'), 0) AS INTEGER)
		FROM most_item WHERE account_id=? AND kind='email' AND json_valid(payload) AND
		((json_extract(payload, '$.attachment_source.mailbox')=? AND json_extract(payload, '$.attachment_source.uid_validity')=?) OR
		(?=0 AND json_extract(payload, '$.attachment_source') IS NULL AND json_extract(payload, '$.uid_validity')=?))`,
		a.opts.AccountID, folder, validity, sent, validity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[uint32]bool{}
	for rows.Next() {
		var uid uint32
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		seen[uid] = true
	}
	return seen, rows.Err()
}
