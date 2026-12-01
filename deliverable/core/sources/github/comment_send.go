package github

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"most/core/store"
)

// Reply saves the actual Markdown before attempting one post to the resolved thread.
func (a *Account) Reply(ctx context.Context, conv *store.Conversation, text string, replyTo *store.Item) (*store.Item, error) {
	return a.sendComment(ctx, conv, text, replyTo, true)
}

// RetainOfflineReply records a definite local failure without making a request.
func (a *Account) RetainOfflineReply(ctx context.Context, conv *store.Conversation, text string, replyTo *store.Item) (*store.Item, error) {
	return a.sendComment(ctx, conv, text, replyTo, false)
}

func (a *Account) sendComment(ctx context.Context, conv *store.Conversation, text string, replyTo *store.Item, online bool) (*store.Item, error) {
	body := strings.TrimSpace(text)
	if body == "" {
		return nil, errors.New("empty comment")
	}
	ts, r, err := a.Thread(ctx, conv)
	if err != nil {
		return nil, err
	}
	if r.AccountID != a.opts.AccountID || r.Number <= 0 || r.Type == "discussion" && ts.NodeID == "" {
		return nil, errors.New("this GitHub thread has no resolved post target")
	}
	if replyTo != nil {
		if replyTo.Kind != "github" || replyTo.Redacted || replyTo.AccountID != r.AccountID || replyTo.ConversationID != conv.ID ||
			strings.HasPrefix(replyTo.NativeID, r.NativeID()+"/"+store.GitHubLocalCommentPrefix) ||
			replyTo.SendStatus == "pending" || replyTo.SendStatus == "failed" || replyTo.SendStatus == "uncertain" {
			return nil, errors.New("the GitHub reply target is unavailable")
		}
		if _, err := DecodePayload(replyTo.Payload); err != nil {
			return nil, err
		}
		body = Quote(replyTo) + body
	}

	st := a.opts.Store
	unlock := st.LockGitHubComments(a.opts.AccountID)
	defer unlock()
	me := ghUser{Login: a.opts.Login}
	sender, err := a.identity(ctx, me)
	if err != nil {
		return nil, err
	}
	p := &Payload{Type: "comment", ThreadType: r.Type, Repo: r.FullName(), Number: r.Number, Author: me.Login, Body: body}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	it := &store.Item{
		AccountID: r.AccountID, ConversationID: conv.ID, Kind: "github",
		NativeID: a.itemNativeID(r, store.GitHubLocalCommentPrefix+rand.Text()),
		FromMe:   true, TS: a.opts.Now().UnixMilli(), Summary: Summary(p), Payload: raw, SendStatus: "pending",
	}
	if sender != 0 {
		it.SenderIdentityID = &sender
	}
	if !online {
		it.SendStatus, it.SendError = "failed", "The GitHub account is unavailable."
	}
	inserted, err := st.InsertHistoricalItem(ctx, it)
	if err != nil {
		return nil, err
	}
	if !inserted {
		return nil, errors.New("could not save the GitHub comment")
	}
	if a.opts.Sink != nil {
		saved := *it
		a.opts.Sink.ItemAdded(ctx, &saved, false)
	}
	if !online {
		return it, nil
	}

	suffix, created, err := a.postComment(ctx, r, ts.NodeID, p)
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err != nil {
		var rejected *commentNotPosted
		status, reason := "uncertain", ""
		if errors.As(err, &rejected) {
			status, reason = "failed", rejected.Error()
		}
		if _, saveErr := st.SetItemSendStatus(saveCtx, it.NativeID, status, reason); saveErr != nil {
			a.log.Warn().Err(saveErr).Msg("Could not record GitHub comment outcome")
			return it, nil
		}
		it.SendStatus, it.SendError = status, reason
	} else {
		remoteID := a.itemNativeID(r, suffix)
		raw, _ := json.Marshal(p)
		posted := *it
		if sentAt, parseErr := time.Parse(time.RFC3339, created); parseErr == nil {
			posted.TS = sentAt.UnixMilli()
		}
		receiptErr := st.RecordGitHubCommentReceipt(saveCtx, it, remoteID)
		if saveErr := st.ConfirmGitHubComment(saveCtx, &posted, remoteID, Summary(p), raw); saveErr != nil {
			a.log.Warn().Err(saveErr).Msg("Could not promote the saved GitHub comment")
			status := "sent"
			if receiptErr != nil {
				a.log.Warn().Err(receiptErr).Msg("Could not save the GitHub comment receipt")
				status = "uncertain"
			}
			if _, statusErr := st.SetItemSendStatus(saveCtx, it.NativeID, status, ""); statusErr == nil {
				it.SendStatus = status
			}
		} else {
			it.NativeID, it.SendStatus, it.Summary, it.Payload, it.TS = remoteID, "sent", Summary(p), raw, posted.TS
		}
		if saveErr := a.markDirectInvolvement(saveCtx, r); saveErr != nil {
			a.log.Warn().Err(saveErr).Msg("Could not save GitHub participation evidence")
		}
	}
	if a.opts.Sink != nil {
		a.opts.Sink.ItemChanged(saveCtx, conv.ID, it.NativeID)
	}
	return it, nil
}

type commentNotPosted struct{ reason string }

func (e *commentNotPosted) Error() string { return e.reason }

func (a *Account) postComment(ctx context.Context, r store.GitHubThreadRef, discussion string, p *Payload) (string, string, error) {
	if r.Type == "discussion" {
		var out struct {
			AddDiscussionComment struct {
				Comment gqlComment `json:"comment"`
			} `json:"addDiscussionComment"`
		}
		err := a.client.graphQL(ctx, `mutation($id: ID!, $body: String!) { addDiscussionComment(input: {discussionId: $id, body: $body}) { comment { `+gqlFields+` } } }`,
			map[string]any{"id": discussion, "body": p.Body}, &out, true)
		c := out.AddDiscussionComment.Comment
		if c.ID == "" {
			if err == nil {
				err = errors.New("GitHub did not return a discussion comment ID")
			}
			return "", "", err
		}
		p.ID, p.NodeID, p.URL, p.UpdatedAt = c.DatabaseID, c.ID, c.URL, c.UpdatedAt
		return "comment/" + c.ID, c.CreatedAt, nil
	}
	resp, err := a.client.do(ctx, Request{Method: http.MethodPost, Path: repoPath(r) + "/issues/" + strconv.Itoa(r.Number) + "/comments",
		Body: map[string]string{"body": p.Body}}, true)
	if err != nil {
		return "", "", err
	}
	var c ghComment
	if err := json.Unmarshal(resp.Body, &c); err != nil {
		return "", "", err
	}
	if c.ID <= 0 {
		return "", "", errors.New("GitHub did not return a comment ID")
	}
	p.ID, p.NodeID, p.URL, p.UpdatedAt = c.ID, c.NodeID, c.HTMLURL, c.UpdatedAt
	return "comment/" + itoa(c.ID), c.CreatedAt, nil
}

// markDirectInvolvement records only the posting evidence, preserving current sync state.
func (a *Account) markDirectInvolvement(ctx context.Context, r store.GitHubThreadRef) error {
	_, err := a.opts.Store.DB.ExecContext(ctx, `INSERT INTO most_source_state (account_id, key, value)
		VALUES (?, ?, '{"direct_involvement":true}')
		ON CONFLICT(account_id, key) DO UPDATE SET value = json_set(most_source_state.value, '$.direct_involvement', json('true'))`,
		a.opts.AccountID, threadKey(r))
	return err
}
