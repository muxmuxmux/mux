//go:build !no_telegram

package networks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	telegram "go.mau.fi/mautrix-telegram/pkg/connector"
	"go.mau.fi/mautrix-telegram/pkg/gotd/telegram/downloader"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tg"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tgerr"
	"maunium.net/go/mautrix/bridgev2"
)

// Telegram stories and birthdays for Graph (graph.md "Telegram stories and birthdays"), through the
// login's own gotd client (gotdClient). Listing stories does not mark them seen; only
// telegramMarkStorySeen does, on the user's tap.

func init() {
	Graph.TelegramStories = telegramStories
	Graph.TelegramBirthdays = telegramBirthdays
	Graph.TelegramMarkStorySeen = telegramMarkStorySeen
	Graph.FloodWait = func(err error) (time.Duration, bool) { return tgerr.AsFloodWait(err) }
}

// maxStoryPages and maxPeerFetches bound one poll.
const (
	maxStoryPages  = 5
	maxPeerFetches = 30
	// storyFileTimeout bounds one story's download; a slow one is skipped, the story kept without media.
	storyFileTimeout = 45 * time.Second
)

func telegramAPI(login *bridgev2.UserLogin) (*tg.Client, error) {
	tc, ok := login.Client.(*telegram.TelegramClient)
	if !ok || !tc.IsLoggedIn() {
		return nil, errors.New("telegram is not connected")
	}
	cli := gotdClient(tc)
	if cli == nil {
		return nil, errors.New("telegram client unavailable")
	}
	return cli.API(), nil
}

func telegramStories(ctx context.Context, login *bridgev2.UserLogin, maxBytes int) ([]TelegramStory, error) {
	api, err := telegramAPI(login)
	if err != nil {
		return nil, err
	}
	hashes := map[int64]int64{}
	addUsers := func(us []tg.UserClass) {
		for _, u := range us {
			if user, ok := u.(*tg.User); ok {
				hashes[user.ID] = user.AccessHash
			}
		}
	}
	var peers []tg.PeerStories
	req := &tg.StoriesGetAllStoriesRequest{}
	for page := 0; page < maxStoryPages; page++ {
		res, err := api.StoriesGetAllStories(ctx, req)
		if err != nil {
			return nil, err
		}
		all, ok := res.(*tg.StoriesAllStories)
		if !ok {
			break // not modified
		}
		addUsers(all.Users)
		peers = append(peers, all.PeerStories...)
		if !all.HasMore || all.State == "" {
			break
		}
		req = &tg.StoriesGetAllStoriesRequest{Next: true, State: all.State}
	}
	dl := downloader.NewDownloader()
	var out []TelegramStory
	fetches := 0
	for _, ps := range peers {
		pu, ok := ps.Peer.(*tg.PeerUser)
		if !ok {
			continue // channels and groups are not people
		}
		items := ps.Stories
		// The list may carry "skipped" stubs; one peer request fills them in.
		skipped := false
		for _, it := range items {
			if _, ok := it.(*tg.StoryItemSkipped); ok {
				skipped = true
			}
		}
		if skipped && fetches < maxPeerFetches {
			fetches++
			if full, err := api.StoriesGetPeerStories(ctx, &tg.InputPeerUser{UserID: pu.UserID, AccessHash: hashes[pu.UserID]}); err == nil {
				addUsers(full.Users)
				items = full.Stories.Stories
			} else if _, flood := tgerr.AsFloodWait(err); flood {
				return out, err
			}
		}
		for _, it := range items {
			s, ok := it.(*tg.StoryItem)
			if !ok {
				continue
			}
			st := TelegramStory{UserID: pu.UserID, AccessHash: hashes[pu.UserID], StoryID: s.ID, Date: int64(s.Date) * 1000,
				Expire: int64(s.ExpireDate) * 1000, Caption: s.Caption}
			loc, mime, size := storyLocation(s.Media)
			st.Mime = mime
			if loc != nil && (size == 0 || size <= int64(maxBytes)) && ctx.Err() == nil {
				var buf bytes.Buffer
				fileCtx, cancel := context.WithTimeout(ctx, storyFileTimeout)
				_, err := dl.Download(api, loc).Stream(fileCtx, &limitWriter{w: &buf, n: maxBytes})
				cancel()
				if err == nil {
					st.Data = buf.Bytes()
				} else if _, flood := tgerr.AsFloodWait(err); flood {
					return out, err
				}
			}
			out = append(out, st)
		}
	}
	return out, nil
}

// storyLocation is the file of a story's photo (its largest size) or video.
func storyLocation(m tg.MessageMediaClass) (tg.InputFileLocationClass, string, int64) {
	switch media := m.(type) {
	case *tg.MessageMediaPhoto:
		p, ok := media.Photo.(*tg.Photo)
		if !ok {
			return nil, "", 0
		}
		best, bestPx := "", 0
		for _, sz := range p.Sizes {
			switch v := sz.(type) {
			case *tg.PhotoSize:
				if v.W*v.H > bestPx {
					best, bestPx = v.Type, v.W*v.H
				}
			case *tg.PhotoSizeProgressive:
				if v.W*v.H > bestPx {
					best, bestPx = v.Type, v.W*v.H
				}
			}
		}
		if best == "" {
			return nil, "", 0
		}
		return &tg.InputPhotoFileLocation{ID: p.ID, AccessHash: p.AccessHash, FileReference: p.FileReference, ThumbSize: best},
			"image/jpeg", 0
	case *tg.MessageMediaDocument:
		d, ok := media.Document.(*tg.Document)
		if !ok {
			return nil, "", 0
		}
		return &tg.InputDocumentFileLocation{ID: d.ID, AccessHash: d.AccessHash, FileReference: d.FileReference},
			d.MimeType, d.Size
	}
	return nil, "", 0
}

// limitWriter stops a download that grows past n bytes.
type limitWriter struct {
	w interface{ Write([]byte) (int, error) }
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if len(p) > l.n {
		return 0, fmt.Errorf("story media larger than the limit")
	}
	l.n -= len(p)
	return l.w.Write(p)
}

func telegramBirthdays(ctx context.Context, login *bridgev2.UserLogin) ([]TelegramBirthday, error) {
	api, err := telegramAPI(login)
	if err != nil {
		return nil, err
	}
	res, err := api.ContactsGetBirthdays(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]TelegramBirthday, 0, len(res.Contacts))
	for _, c := range res.Contacts {
		b := TelegramBirthday{UserID: c.ContactID, Day: c.Birthday.Day, Month: c.Birthday.Month}
		if y, ok := c.Birthday.GetYear(); ok {
			b.Year = y
		}
		out = append(out, b)
	}
	return out, nil
}

func telegramMarkStorySeen(ctx context.Context, login *bridgev2.UserLogin, userID, accessHash int64, storyID int) error {
	api, err := telegramAPI(login)
	if err != nil {
		return err
	}
	_, err = api.StoriesReadStories(ctx, &tg.StoriesReadStoriesRequest{Peer: &tg.InputPeerUser{UserID: userID, AccessHash: accessHash},
		MaxID: storyID})
	return err
}
