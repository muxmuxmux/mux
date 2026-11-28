package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"most/core/store"
)

// Actions (github.md "Actions"): each runs only because the user tapped it.

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// MarkRead marks a thread's notification read on GitHub; the conversation is already read locally.
func (a *Account) MarkRead(ctx context.Context, conv *store.Conversation) error {
	ts, r, err := a.Thread(ctx, conv)
	if err != nil {
		return err
	}
	if !ts.Unread || ts.NotificationID == "" {
		return nil
	}
	if _, err = a.client.Do(ctx, Request{Method: http.MethodPatch, Path: "/notifications/threads/" + ts.NotificationID}); err != nil {
		return err
	}
	ts.Unread = false
	return a.saveThread(ctx, r, ts)
}

// ThreadAction runs done, unsubscribe or refresh on a thread.
func (a *Account) ThreadAction(ctx context.Context, conv *store.Conversation, action string) error {
	ts, r, err := a.Thread(ctx, conv)
	if err != nil {
		return err
	}
	switch action {
	case "refresh":
		ts.Synced = ""
		users := map[string]bool{}
		if r.Type == "discussion" {
			err = a.fetchDiscussion(ctx, conv.ID, r, ts, false, users)
		} else {
			err = a.fetchIssue(ctx, conv.ID, r, ts, false, users)
		}
		if err != nil {
			return err
		}
		if _, err = a.opts.Store.ReconcileGitHubDiscussions(ctx, a.opts.AccountID); err != nil {
			return err
		}
		a.refreshContributorProfiles(ctx, conv.ID)
		ts.Synced = ts.UpdatedAt
	case "unsubscribe":
		if ts.NotificationID == "" {
			return errors.New("this thread has no GitHub notification to unsubscribe from")
		}
		if _, err = a.client.Do(ctx, Request{Method: http.MethodPut, Path: "/notifications/threads/" + ts.NotificationID + "/subscription",
			Body: map[string]bool{"ignored": true}}); err != nil {
			return err
		}
		fallthrough
	case "done":
		if ts.NotificationID != "" {
			if _, err = a.client.Do(ctx, Request{Method: http.MethodDelete, Path: "/notifications/threads/" + ts.NotificationID}); err != nil {
				return err
			}
		}
		ts.Done, ts.Unread = true, false
	default:
		return fmt.Errorf("unknown GitHub action %q", action)
	}
	if err = a.saveThread(ctx, r, ts); err != nil {
		return err
	}
	return a.finishConversation(ctx, conv.ID, r, ts)
}

// Quote is the markdown quote a reply to one item starts with (github.md "Actions").
func Quote(it *store.Item) string {
	p, err := DecodePayload(it.Payload)
	if err != nil {
		return ""
	}
	body := strings.TrimSpace(stripQuotes(p.Body))
	lines := strings.Split(body, "\n")
	if len(lines) > 4 {
		lines = append(lines[:4], "…")
	}
	var b strings.Builder
	if p.Author != "" {
		b.WriteString("> @" + p.Author + " wrote:\n")
	}
	for _, l := range lines {
		b.WriteString("> " + l + "\n")
	}
	return b.String() + "\n"
}

// stripQuotes drops a body's own quoted lines, so quotes do not nest.
func stripQuotes(body string) string {
	var out []string
	for _, l := range strings.Split(body, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), ">") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// Reply posts a comment to a thread, quoting replyTo when set, and stores it as the user's item.
func (a *Account) Reply(ctx context.Context, conv *store.Conversation, text string, replyTo *store.Item) (*store.Item, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("empty comment")
	}
	ts, r, err := a.Thread(ctx, conv)
	if err != nil {
		return nil, err
	}
	body := text
	if replyTo != nil {
		body = Quote(replyTo) + text
	}
	me := ghUser{Login: a.opts.Login}
	if r.Type == "discussion" {
		if ts.NodeID == "" {
			return nil, errors.New("this discussion has not synced yet")
		}
		var out struct {
			AddDiscussionComment struct {
				Comment gqlComment `json:"comment"`
			} `json:"addDiscussionComment"`
		}
		if err = a.client.GraphQL(ctx, `mutation($id: ID!, $body: String!) { addDiscussionComment(input: {discussionId: $id, body: $body}) { comment { `+gqlFields+` } } }`,
			map[string]any{"id": ts.NodeID, "body": body}, &out); err != nil {
			return nil, err
		}
		c := out.AddDiscussionComment.Comment
		p := &Payload{Type: "comment", ID: c.DatabaseID, NodeID: c.ID, Body: c.Body, URL: c.URL, UpdatedAt: c.UpdatedAt}
		if err = a.storeItem(ctx, conv.ID, r, "comment/"+c.ID, me, c.CreatedAt, p, false, map[string]bool{}); err != nil {
			return nil, err
		}
		ts.DirectInvolvement = true
		if err = a.saveThread(ctx, r, ts); err != nil {
			a.log.Warn().Err(err).Msg("Could not save GitHub participation evidence")
		}
		return a.opts.Store.ItemByNativeID(ctx, a.itemNativeID(r, "comment/"+c.ID))
	}
	resp, err := a.client.Do(ctx, Request{Method: http.MethodPost, Path: repoPath(r) + "/issues/" + strconv.Itoa(r.Number) + "/comments",
		Body: map[string]string{"body": body}})
	if err != nil {
		return nil, err
	}
	var cm ghComment
	if err = json.Unmarshal(resp.Body, &cm); err != nil {
		return nil, err
	}
	if cm.CreatedAt == "" {
		cm.CreatedAt = a.opts.Now().UTC().Format(time.RFC3339)
	}
	p := &Payload{Type: "comment", ID: cm.ID, NodeID: cm.NodeID, Body: cm.Body, URL: cm.HTMLURL, UpdatedAt: cm.UpdatedAt}
	suffix := "comment/" + itoa(cm.ID)
	if err = a.storeItem(ctx, conv.ID, r, suffix, me, cm.CreatedAt, p, false, map[string]bool{}); err != nil {
		return nil, err
	}
	// The comment is the newest: later syncs need not fetch it again.
	ts.Since = maxTime(ts.Since, cm.UpdatedAt)
	ts.DirectInvolvement = true
	if err = a.saveThread(ctx, r, ts); err != nil {
		return nil, err
	}
	return a.opts.Store.ItemByNativeID(ctx, a.itemNativeID(r, suffix))
}

var commentSuffix = regexp.MustCompile(`/(opening|comment|review_comment|review)/([^/]+)$`)

// React adds (on) or removes (off) one of the user's reactions on an item.
func (a *Account) React(ctx context.Context, it *store.Item, content string, on bool) error {
	if _, ok := graphQLReaction[content]; !ok {
		return fmt.Errorf("GitHub has no %q reaction", content)
	}
	conv, err := a.opts.Store.GetConversation(ctx, it.ConversationID)
	if err != nil || conv == nil {
		return errors.New("no such thread")
	}
	_, r, err := a.Thread(ctx, conv)
	if err != nil {
		return err
	}
	p, err := DecodePayload(it.Payload)
	if err != nil {
		return err
	}
	m := commentSuffix.FindStringSubmatch(it.NativeID)
	if m == nil || m[1] == "review" {
		return errors.New("reviews cannot take reactions")
	}
	if p.MyReactions == nil {
		p.MyReactions = map[string]string{}
	}
	if p.Reactions == nil {
		p.Reactions = map[string]int{}
	}
	_, had := p.MyReactions[content]
	if had == on {
		return nil
	}
	if r.Type == "discussion" || p.ID == 0 && p.NodeID != "" {
		op := "addReaction"
		if !on {
			op = "removeReaction"
		}
		if err = a.client.GraphQL(ctx, `mutation($id: ID!, $c: ReactionContent!) { `+op+`(input: {subjectId: $id, content: $c}) { clientMutationId } }`,
			map[string]any{"id": p.NodeID, "c": graphQLReaction[content]}, nil); err != nil {
			return err
		}
		if on {
			p.MyReactions[content] = ""
		}
	} else {
		var path string
		switch m[1] {
		case "opening":
			path = repoPath(r) + "/issues/" + strconv.Itoa(r.Number) + "/reactions"
		case "comment":
			path = repoPath(r) + "/issues/comments/" + itoa(p.ID) + "/reactions"
		case "review_comment":
			path = repoPath(r) + "/pulls/comments/" + itoa(p.ID) + "/reactions"
		}
		if on {
			resp, err := a.client.Do(ctx, Request{Method: http.MethodPost, Path: path, Body: map[string]string{"content": content}})
			if err != nil {
				return err
			}
			var re struct {
				ID int64 `json:"id"`
			}
			_ = json.Unmarshal(resp.Body, &re)
			p.MyReactions[content] = itoa(re.ID)
		} else {
			id := p.MyReactions[content]
			if id == "" {
				return errors.New("remove this reaction on GitHub; mux did not add it")
			}
			if _, err = a.client.Do(ctx, Request{Method: http.MethodDelete, Path: path + "/" + id}); err != nil {
				return err
			}
		}
	}
	if on {
		p.Reactions[content]++
	} else {
		delete(p.MyReactions, content)
		if p.Reactions[content]--; p.Reactions[content] <= 0 {
			delete(p.Reactions, content)
		}
	}
	raw, _ := json.Marshal(p)
	if err = a.opts.Store.SetItemPayload(ctx, it.ID, raw); err != nil {
		return err
	}
	if a.opts.Sink != nil {
		a.opts.Sink.ItemChanged(ctx, it.ConversationID, it.NativeID)
	}
	return nil
}
