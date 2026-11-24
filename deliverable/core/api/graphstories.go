package api

import (
	"context"
	"errors"
	"sync"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/id"

	"most/core/graph"
	"most/core/networks"
)

// Graph's stories, statuses and Telegram birthdays (graph.md "Stories and statuses", "Telegram
// stories and birthdays"): the Telegram polls, within Telegram's limits, and the one explicit write,
// Mark seen.

const (
	tgStoriesEvery   = 45 * time.Minute
	tgBirthdaysEvery = 7 * time.Hour
	tgStoryMaxBytes  = 20 << 20
)

// graphTelegram remembers when each Telegram account is next due, and any flood wait.
type graphTelegram struct {
	mu        sync.Mutex
	running   bool
	stories   map[string]time.Time
	birthdays map[string]time.Time
}

// pollGraphTelegram runs the Telegram story and birthday polls that are due, one run at a time, off
// the timer's goroutine.
func (c *Core) pollGraphTelegram() {
	if c.graph == nil || c.graph.State() != graph.StateOn || networks.Graph.TelegramStories == nil {
		return
	}
	wantStories := c.graph.SourceOn(c.ctx, graph.SourceTGStories)
	wantBirthdays := c.graph.SourceOn(c.ctx, graph.SourceTGBirthdays)
	if !wantStories && !wantBirthdays {
		return
	}
	t := &c.graphTG
	t.mu.Lock()
	if t.running {
		t.mu.Unlock()
		return
	}
	t.running = true
	if t.stories == nil {
		t.stories, t.birthdays = map[string]time.Time{}, map[string]time.Time{}
	}
	t.mu.Unlock()
	c.sourcesWG.Add(1)
	go func() {
		defer c.sourcesWG.Done()
		defer func() { t.mu.Lock(); t.running = false; t.mu.Unlock() }()
		accounts, err := c.Store.ListAccountsByNetwork(c.ctx, "telegram")
		if err != nil {
			return
		}
		changed := false
		for _, acc := range accounts {
			login, err := c.bridgeLogin(acc)
			if err != nil {
				continue
			}
			now := time.Now()
			t.mu.Lock()
			storiesDue := wantStories && !now.Before(t.stories[acc.ID])
			birthdaysDue := wantBirthdays && !now.Before(t.birthdays[acc.ID])
			t.mu.Unlock()
			if storiesDue {
				next := now.Add(tgStoriesEvery)
				ch, err := c.fetchTelegramStories(c.ctx, acc.ID, login)
				if err != nil {
					next = c.telegramBackoff(err, now, tgStoriesEvery)
					c.log.Warn().Err(err).Str("account", acc.ID).Msg("Graph could not read Telegram stories")
				}
				changed = changed || ch
				t.mu.Lock()
				t.stories[acc.ID] = next
				t.mu.Unlock()
			}
			if birthdaysDue {
				next := now.Add(tgBirthdaysEvery)
				bs, err := networks.Graph.TelegramBirthdays(c.ctx, login)
				if err != nil {
					next = c.telegramBackoff(err, now, tgBirthdaysEvery)
					c.log.Warn().Err(err).Str("account", acc.ID).Msg("Graph could not read Telegram birthdays")
				} else {
					in := make([]graph.TelegramBirthdayIn, 0, len(bs))
					for _, b := range bs {
						in = append(in, graph.TelegramBirthdayIn{UserID: b.UserID, Day: b.Day, Month: b.Month, Year: b.Year})
					}
					ch, err := c.graph.IngestTelegramBirthdays(c.ctx, acc.ID, in)
					if err != nil {
						c.log.Err(err).Msg("Graph failed to store Telegram birthdays")
					}
					changed = changed || ch
				}
				t.mu.Lock()
				t.birthdays[acc.ID] = next
				t.mu.Unlock()
			}
		}
		if changed {
			c.graphChanged()
		}
	}()
}

// telegramBackoff is when to try again after an error: after a flood wait, as long as Telegram
// asked (and at least the usual interval); otherwise the usual interval.
func (c *Core) telegramBackoff(err error, now time.Time, every time.Duration) time.Time {
	if networks.Graph.FloodWait != nil {
		if d, ok := networks.Graph.FloodWait(err); ok && d > every {
			return now.Add(d + time.Minute)
		}
	}
	return now.Add(every)
}

// fetchTelegramStories lists one account's contacts' stories, keeps their media in the blob store,
// and hands Graph the list.
func (c *Core) fetchTelegramStories(ctx context.Context, accountID string, login *bridgev2.UserLogin) (bool, error) {
	stories, err := networks.Graph.TelegramStories(ctx, login, tgStoryMaxBytes)
	if err != nil && len(stories) == 0 {
		return false, err
	}
	in := make([]graph.TelegramStoryIn, 0, len(stories))
	for _, s := range stories {
		blob := ""
		if len(s.Data) > 0 {
			if h, perr := c.blobs.Put(s.Data); perr == nil {
				blob = h
			}
		}
		in = append(in, graph.TelegramStoryIn{UserID: s.UserID, AccessHash: s.AccessHash, StoryID: s.StoryID, Date: s.Date,
			Expire: s.Expire, Caption: s.Caption, Mime: s.Mime, BlobRef: blob})
	}
	changed, ierr := c.graph.IngestTelegramStories(ctx, accountID, in)
	if ierr != nil {
		return changed, ierr
	}
	return changed, err
}

// markStorySeen sends the network's seen receipt for one status or story, on the user's tap.
func (c *Core) markStorySeen(key string) error {
	t, err := c.graph.SeenTargetOf(c.ctx, key)
	if err != nil {
		return err
	}
	switch t.Network {
	case "whatsapp":
		if networks.Graph.WhatsAppMarkStatusSeen == nil {
			return errors.New("WhatsApp is not part of this build")
		}
		it, err := c.Store.ItemByNativeID(c.ctx, t.ItemNativeID)
		if err != nil || it == nil {
			return errors.New("this status is gone")
		}
		acc, err := c.Store.GetAccount(c.ctx, it.AccountID)
		if err != nil || acc == nil {
			return errors.New("the WhatsApp account is gone")
		}
		login, err := c.bridgeLogin(acc)
		if err != nil {
			return err
		}
		h, err := c.bridge(acc.BridgeID)
		if err != nil {
			return err
		}
		msg, err := h.br.DB.Message.GetPartByMXID(c.ctx, id.EventID(t.ItemNativeID))
		if err != nil || msg == nil {
			return errors.New("WhatsApp does not know this status any more")
		}
		if err = networks.Graph.WhatsAppMarkStatusSeen(c.ctx, login, msg.ID); err != nil {
			return err
		}
		c.log.Info().Msg("Marked a WhatsApp status seen at the user's request")
		return nil
	case "telegram":
		if networks.Graph.TelegramMarkStorySeen == nil {
			return errors.New("Telegram is not part of this build")
		}
		acc, err := c.Store.GetAccount(c.ctx, t.AccountID)
		if err != nil || acc == nil {
			return errors.New("the Telegram account is gone")
		}
		login, err := c.bridgeLogin(acc)
		if err != nil {
			return err
		}
		if err = networks.Graph.TelegramMarkStorySeen(c.ctx, login, t.UserID, t.AccessHash, t.StoryID); err != nil {
			return err
		}
		c.log.Info().Msg("Marked a Telegram story seen at the user's request")
		return nil
	}
	return errors.New("this story cannot be marked seen")
}
