package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"maunium.net/go/mautrix/id"

	"most/core/logos"
	"most/core/sources/gmail"
	"most/core/store"
)

// Product pictures of tracking chats (shopping.md "Chat pictures"): where they are stored, the
// store-logo fallback, and the remote fetch, which runs at the sender-logo poll and only for emails
// whose remote pictures the user allows.

// picturesPerPass bounds the remote pictures one poll reads.
const picturesPerPass = 40

// maxPictureBytes bounds one remote picture.
const maxPictureBytes = 2 << 20

func (c *Core) putPicture(data []byte) (string, error) {
	if c.blobs == nil {
		return "", errors.New("no blob store")
	}
	hash, err := c.blobs.Put(data)
	if err != nil {
		return "", err
	}
	return string(c.blobs.URI(hash)), nil
}

func (c *Core) readPicture(uri string) ([]byte, error) {
	if c.blobs == nil {
		return nil, errors.New("no blob store")
	}
	p, err := c.blobs.PathFor(id.ContentURIString(uri))
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

// storeLogo is a store domain's logo: its BIMI logo while BIMI is on, else its website icon while
// website icons are on (sender-logos.md); "" for none.
func (c *Core) storeLogo(ctx context.Context, domain string) string {
	set, err := c.Store.LogoSettings(ctx)
	if err != nil {
		return ""
	}
	org := logos.OrgDomain(domain)
	if set.BIMI {
		if l, _ := c.Store.SenderLogo(ctx, org, store.LogoBIMI); l.Usable() {
			return l.Blob
		}
	}
	if set.Favicon {
		if l, _ := c.Store.SenderLogo(ctx, org, store.LogoFavicon); l.Usable() {
			return l.Blob
		}
	}
	return ""
}

// picturesAllowed reports whether an email's remote product pictures may be fetched: the user
// turned on product pictures from shop emails, loaded this email's remote images once, or approved
// the sender's remote images.
func (c *Core) picturesAllowed(ctx context.Context, native string) bool {
	if c.tracking.Settings(ctx).ProductPictures {
		return true
	}
	if v, _ := c.Store.Meta(ctx, remoteImagesOnceKey(native)); v != "" {
		return true
	}
	it, err := c.Store.ItemByNativeID(ctx, native)
	if err != nil || it == nil || it.Kind != "email" {
		return false
	}
	payload, err := gmail.DecodePayload(it.Payload)
	if err != nil {
		return false
	}
	ok, _ := c.remoteImagesApproved(it, payload)
	return ok
}

// getPicture is a plain GET of a product picture: https only, no cookies, a neutral client name, a
// few https redirects, an image type and a size cap.
func getPicture(ctx context.Context, u string) ([]byte, error) {
	if !strings.HasPrefix(u, "https://") {
		return nil, errors.New("not https")
	}
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || req.URL.Scheme != "https" {
			return errors.New("redirect refused")
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "most-pictures/1")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "image/") {
		return nil, errors.New("not an image")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPictureBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxPictureBytes {
		return nil, errors.New("too large")
	}
	return b, nil
}

// remoteImagesOnceKey is the meta key of an email whose remote images the user loaded once
// ("Load once", email.md "Rendering"), so its product pictures may be fetched.
func remoteImagesOnceKey(native string) string { return "remote_images_once:" + native }

// kickTrackingPictures runs a picture pass now, off the caller's goroutine, after the user allowed
// remote images: the chats of those emails get their pictures without waiting for the poll. One
// pass at a time; a kick during a pass runs one more after it.
func (c *Core) kickTrackingPictures() {
	if c.tracking == nil {
		return
	}
	if !c.trk.pictures.CompareAndSwap(false, true) {
		c.trk.picturesAgain.Store(true)
		return
	}
	c.sourcesWG.Add(1)
	go func() {
		defer c.sourcesWG.Done()
		for {
			c.trk.picturesAgain.Store(false)
			c.fetchTrackingPictures(c.ctx)
			if c.ctx.Err() != nil || !c.trk.picturesAgain.Load() {
				c.trk.pictures.Store(false)
				return
			}
		}
	}()
}

// fetchTrackingPictures reads the allowed remote product pictures, at the sender-logo poll.
func (c *Core) fetchTrackingPictures(ctx context.Context) {
	if c.tracking == nil {
		return
	}
	get := c.pictureGet
	if get == nil {
		get = getPicture
	}
	n := c.tracking.FetchPictures(ctx, func(native, _ string) bool { return c.picturesAllowed(ctx, native) }, get, picturesPerPass)
	if n > 0 {
		c.log.Info().Int("pictures", n).Msg("Tracking chat pictures updated")
		c.publish(map[string]any{"type": "hub.changed"})
	}
}
