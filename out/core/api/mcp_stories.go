package api

import (
	"context"
	"encoding/json"
	"time"

	"most/core/prompts"
	"most/core/store"
	tb "most/core/toolbroker"
)

// Story reads for MCP (mcp-server.md "Tool catalog"): metadata and captions of stories already
// cached on the device. They read only the local store, so no view receipt is ever sent.

const mcpStoryWindow = 48 * time.Hour

func (c *Core) registerMuxStoryReadTools(b *tb.Broker) {
	listStoriesPrompt := prompts.MustTool("mux__list_stories")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.list_stories", Group: tb.GroupRead, Title: "List stories", Scopes: []tb.Scope{tb.ScopeStories}, Annotations: readOnly,
		Description: listStoriesPrompt.Description,
		Input:       listStoriesPrompt.Input,
		Run:         c.mcpListStories,
	})
	getStoryPrompt := prompts.MustTool("mux__get_story")
	b.MustRegister(tb.RegistryMux, tb.Tool{
		Name: "mux.get_story", Group: tb.GroupRead, Title: "Get story", Scopes: []tb.Scope{tb.ScopeStories}, Annotations: readOnly,
		Description: getStoryPrompt.Description,
		Input:       getStoryPrompt.Input,
		Run:         c.mcpGetStory,
	})
}

// storyFeed reports whether a story's private feed is inside the profile and account grant.
func (s *mcpScope) storyFeed(ctx context.Context, conv *store.Conversation) bool {
	return conv != nil && conv.Kind == store.KindStoryFeed && s.call.AccountAllowed(conv.Network, conv.AccountID) &&
		s.members.In(conv, s.call.Profile) && s.c.storyAccountEnabled(ctx, conv.AccountID)
}

func (c *Core) storyRecord(ctx context.Context, it *store.Item, cv *store.Conversation, profile string) tb.Record {
	r := tb.Record{Trust: tb.TrustUntrusted, Kind: "story", NetworkID: cv.Network, SourceAccountID: cv.AccountID,
		ProfileID: profile, ItemID: idStr(it.ID), Time: it.TS, Sender: &tb.Sender{Name: it.SenderName}}
	fields := map[string]any{"has_media": it.BlobRef != ""}
	if it.SenderIdentityID != nil {
		if ident, err := c.reads.GetIdentity(ctx, *it.SenderIdentityID); err == nil && ident != nil {
			r.Sender.ID = ident.NativeID
			if r.Sender.Name == "" {
				r.Sender.Name = ident.DisplayName
			}
		}
		if pid, _, _, err := c.reads.PersonOfIdentity(ctx, *it.SenderIdentityID); err == nil && pid != 0 {
			fields["person_id"] = idStr(pid)
		}
	}
	body := it.Summary
	if b := messageBody(it.Payload); b != "" {
		body = b
	}
	if it.Redacted {
		body, fields["deleted"] = "", true
	}
	r.Body, r.BodyTruncated = clip(body, mcpBodyMax)
	r.Fields, _ = json.Marshal(fields)
	return r
}

func (c *Core) mcpListStories(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID  string   `json:"profile_id"`
		AccountIDs []string `json:"account_ids"`
		PersonID   string   `json:"person_id"`
		tb.Page
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	var cur keysetCursor
	if in.Cursor != "" {
		if err := call.OpenCursor(in.Cursor, &cur); err != nil {
			return nil, err
		}
	}
	since := c.now().Add(-mcpStoryWindow).UnixMilli()
	keep := s.accountFilter(in.AccountIDs)
	convs := map[int64]*store.Conversation{}
	r := &tb.Result{}
	size := in.Size()
	for scanned := 0; len(r.Records) < size && scanned < 2000; {
		items, err := c.reads.StoryItems(ctx, since, cur.TS, cur.ID, 200)
		if err != nil {
			return nil, mcpToolFailure("mux__list_stories", tb.ErrTemporarilyUnavailable, "stories_are_unavailable", nil)
		}
		leftover := false
		for _, it := range items {
			if len(r.Records) == size {
				leftover = true
				break
			}
			cur = keysetCursor{TS: it.TS, ID: it.ID}
			cv, seen := convs[it.ConversationID]
			if !seen {
				cv, _ = c.reads.GetConversation(ctx, it.ConversationID)
				if !s.storyFeed(ctx, cv) || !keep(cv) {
					cv = nil
				}
				convs[it.ConversationID] = cv
			}
			if cv == nil {
				continue
			}
			rec := c.storyRecord(ctx, it, cv, call.Profile)
			if in.PersonID != "" {
				var f struct {
					PersonID string `json:"person_id"`
				}
				_ = json.Unmarshal(rec.Fields, &f)
				if f.PersonID != in.PersonID {
					continue
				}
			}
			r.Records = append(r.Records, rec)
		}
		scanned += len(items)
		// A short batch ends the stories only when the page took all of it.
		if !leftover && len(items) < 200 {
			cur = keysetCursor{}
			break
		}
	}
	// A full page, and a scan that stopped at its bound with stories left, continue from cur.
	if cur != (keysetCursor{}) {
		if r.NextCursor, err = call.SealCursor(cur); err != nil {
			return nil, err
		}
	}
	return r, mcpToolData(r, "mux__list_stories", "success", map[string]any{"count": len(r.Records)})
}

func (c *Core) mcpGetStory(ctx context.Context, call *tb.Call) (*tb.Result, error) {
	var in struct {
		ProfileID string `json:"profile_id"`
		AccountID string `json:"account_id"`
		StoryID   string `json:"story_id"`
	}
	if err := call.Decode(&in); err != nil {
		return nil, err
	}
	id, err := parseID(in.StoryID, "story")
	if err != nil {
		return nil, err
	}
	s, err := c.mcpScopeFor(ctx, call)
	if err != nil {
		return nil, err
	}
	it, err := c.reads.GetItem(ctx, id)
	if err != nil || it == nil || it.Kind != store.KindStory || it.RelationType != "" || it.AccountID != in.AccountID {
		return nil, mcpToolFailure("mux__get_story", tb.ErrNotFound, "no_such_story", nil)
	}
	cv, err := c.reads.GetConversation(ctx, it.ConversationID)
	if err != nil || !s.storyFeed(ctx, cv) {
		return nil, mcpToolFailure("mux__get_story", tb.ErrNotFound, "no_such_story", nil)
	}
	return &tb.Result{Records: []tb.Record{c.storyRecord(ctx, it, cv, call.Profile)}}, nil
}
