package tracking

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	trk "most/core/tracking"
)

// Chat pictures (shopping.md "Chat pictures"), on fictional emails.

func pngOf(t *testing.T, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func (f *fixture) avatar(conv int64) string {
	f.t.Helper()
	c, err := f.st.GetConversation(context.Background(), conv)
	if err != nil || c == nil {
		f.t.Fatal(err)
	}
	return c.Avatar
}

const orderHTML = `<html><body><img src="https://shop.example.com/logo.png" width="160" height="40" alt="Example Shop">
<img src="https://shop.example.com/o.gif?u=alice%40example.com" width="1" height="1">
<table><tr><td><img src="cid:mug@example.com" width="80" height="80"></td><td>Travel Mug × 1 $18.00</td></tr>
<tr><td><img src="https://cdn.shop.example.com/products/coffee.jpg?v=2" width="80" height="80"></td><td>Ground Coffee × 2 $28.00</td></tr></table>
<p>Order #1001</p><p>Shipping address: 1 Example Street</p><p>Total $46.00 CAD</p></body></html>`

func TestAnOrderChatShowsItsProductPictures(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.live()
	f.inline = map[string][]byte{"mug@example.com": pngOf(t, color.RGBA{200, 0, 0, 255})}
	f.email(f.now, "orders@shop.example.com", "Example Shop", "Order #1001 confirmed", "", orderHTML, dmarc("shop.example.com"))
	f.scan()
	o := f.orders()
	if len(o) != 1 {
		t.Fatalf("one order: %+v", o)
	}
	// The embedded picture at once; the remote one waits.
	first := f.avatar(o[0].conv)
	if first == "" || f.e.PendingPictures(ctx) != 1 {
		t.Fatalf("embedded picture %q, pending %d", first, f.e.PendingPictures(ctx))
	}
	// Not allowed: nothing is fetched.
	var asked []string
	get := func(_ context.Context, u string) ([]byte, error) {
		asked = append(asked, u)
		return pngOf(t, color.RGBA{0, 0, 200, 255}), nil
	}
	if n := f.e.FetchPictures(ctx, func(string, string) bool { return false }, get, 10); n != 0 || len(asked) != 0 {
		t.Fatal("remote pictures need the user's permission")
	}
	// Allowed: one plain GET of the cleaned address, then a two-picture mosaic.
	if n := f.e.FetchPictures(ctx, func(string, string) bool { return true }, get, 10); n != 1 {
		t.Fatalf("changed %d", n)
	}
	if len(asked) != 1 || asked[0] != "https://cdn.shop.example.com/products/coffee.jpg" {
		t.Fatalf("fetched %v", asked)
	}
	if a := f.avatar(o[0].conv); a == first || a == "" || f.e.PendingPictures(ctx) != 0 {
		t.Fatalf("mosaic %q", a)
	}
	// Read once: a later poll fetches nothing.
	f.e.FetchPictures(ctx, func(string, string) bool { return true }, get, 10)
	if len(asked) != 1 {
		t.Fatal("cached")
	}
}

// An email read while a picture is fetched keeps its own picture, and a fetch that is stopped leaves
// its picture due.
func TestAPictureNotedDuringAFetchIsKept(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.live()
	f.email(f.now, "auto-confirm@amazon.ca", "Amazon.ca", `Your Amazon.ca order of "Wool Socks"`,
		"Order # 702-1234567-7654321\nWool Socks\nOrder Total: CA$31.98", "", pass)
	f.scan()
	id := f.orders()[0].id
	note := func(native, u string) {
		f.e.notePictures(ctx, id, &source{authed: true, native: native, domain: "amazon.ca", pics: []trk.ImageRef{{URL: u}}})
	}
	const first, second = "https://m.media-amazon.com/images/I/a.png", "https://m.media-amazon.com/images/I/b.png"
	note("<m1@example.com>", first)
	allow := func(string, string) bool { return true }
	f.e.FetchPictures(ctx, allow, func(context.Context, string) ([]byte, error) {
		note("<m2@example.com>", second)
		return pngOf(t, color.RGBA{0, 0, 200, 255}), nil
	}, 1)
	p := f.e.picturesOf(ctx, id)
	if len(p.Pics) != 2 || p.Pics[0].Blob == "" || p.Pics[1].URL != second || f.e.PendingPictures(ctx) != 1 {
		t.Fatalf("both pictures are kept: %+v", p.Pics)
	}
	stopped, stop := context.WithCancel(ctx)
	f.e.FetchPictures(stopped, allow, func(ctx context.Context, _ string) ([]byte, error) {
		stop()
		return nil, ctx.Err()
	}, 1)
	if f.e.PendingPictures(ctx) != 1 {
		t.Fatal("a stopped fetch is no failure")
	}
}

// A merge keeps the other chat's pictures and fired reminders, and a chat whose row takes the freed
// id, once no item carries it any more, starts with nothing of the merged one.
func TestAMergeMovesTheChatsPicturesAndMarks(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.live()
	amazonShipped(f, f.now, pass)
	f.scan()
	f.text(f.now, "69877", "", "UPS: Your package 1Z999AA10123456999 is in transit.")
	f.scan()
	got := f.all()
	if len(got) != 2 {
		t.Fatalf("two parcels: %+v", got)
	}
	keep, other := got[0], got[1]
	mug := pngOf(t, color.RGBA{200, 0, 0, 255})
	f.e.notePictures(ctx, other.id, &source{authed: true, native: "<m2@example.com>", domain: "ups.com",
		pics: []trk.ImageRef{{CID: "mug@example.com"}}, inline: map[string][]byte{"mug@example.com": mug}})
	shown := f.avatar(other.conv)
	if shown == "" {
		t.Fatal("the mug's picture")
	}
	mark := func(id int64) string { return fmt.Sprintf("reminded/%d/return_window", id) }
	_ = f.st.SetSourceState(ctx, AccountID, mark(other.id), "1")
	f.e.autoLink(ctx, 99, other.id)
	if err := f.e.merge(ctx, keep.id, other.id); err != nil {
		t.Fatal(err)
	}
	if a := f.avatar(keep.conv); a != shown {
		t.Fatalf("the merged chat's picture %q, want %q", a, shown)
	}
	if v, _ := f.st.SourceState(ctx, AccountID, mark(keep.id)); v != "1" {
		t.Fatal("a reminder that fired stays fired")
	}
	if a := f.e.autoLinkOf(ctx, 99); a == nil || a.Order != keep.id {
		t.Fatalf("the grouping follows the merge: %+v", a)
	}
	// An older version left the merged row's state behind.
	_ = f.st.SetSourceStateJSON(ctx, AccountID, picturesKey(other.id), pictures{Pics: []picture{{Source: "<m2@example.com>", Blob: shown}}})
	_ = f.st.SetSourceState(ctx, AccountID, mark(other.id), "1")
	if _, err := f.st.DB.Exec(`DELETE FROM most_item WHERE native_id LIKE ?`, fmt.Sprintf("trk/%d/%%", other.id)); err != nil {
		t.Fatal(err)
	}
	f.text(f.now, "69877", "", "UPS: Your package 1Z999AA10123457005 is in transit.")
	f.scan()
	f.e.RefreshAllPictures(ctx)
	got = f.all()
	next := got[len(got)-1]
	if next.id != other.id {
		t.Fatalf("the freed id is used again: %+v", got)
	}
	if a := f.avatar(next.conv); a == shown || len(f.e.blobsOf(ctx, next.id)) != 0 {
		t.Fatalf("a new chat shows the merged chat's picture: %q", a)
	}
	if v, _ := f.st.SourceState(ctx, AccountID, mark(next.id)); v != "" {
		t.Fatal("a new chat's reminder counts as fired")
	}
}

func TestAParcelTakesItsOrdersPictureAndAStoreFallsBackToItsLogo(t *testing.T) {
	f := newFixture(t)
	f.live()
	f.logos["amazon.ca"] = "mxc://test/amazon-logo"
	f.email(f.now, "auto-confirm@amazon.ca", "Amazon.ca", `Your Amazon.ca order of "Wool Socks"`,
		"Order # 702-1234567-7654321\nWool Socks\nOrder Total: CA$31.98", "", pass)
	f.scan()
	o := f.orders()
	if a := f.avatar(o[0].conv); a != "mxc://test/amazon-logo" {
		t.Fatalf("no product picture: the store's logo, got %q", a)
	}
	f.inline = map[string][]byte{"socks@example.com": pngOf(t, color.RGBA{0, 150, 0, 255})}
	f.email(f.now.Add(time.Hour), "shipment-tracking@amazon.ca", "Amazon.ca", `Shipped: "Wool Socks"`, "",
		`<p>Your package is on the way.</p><p>Order # 702-1234567-7654321</p><p>Carrier: UPS</p><p>Tracking number: `+upsNum+`</p>
		<table><tr><td><img src="cid:socks@example.com" width="90" height="90" alt="Wool Socks"></td><td>Wool Socks</td></tr></table>`, pass)
	f.scan()
	p := f.all()
	if len(p) != 1 {
		t.Fatalf("one parcel: %+v", p)
	}
	oa, pa := f.avatar(o[0].conv), f.avatar(p[0].conv)
	if oa == "mxc://test/amazon-logo" || oa == "" || pa != oa {
		t.Fatalf("the order and its parcel show the socks: %q %q", oa, pa)
	}
}

func TestAnUnauthenticatedEmailGivesNoPicture(t *testing.T) {
	f := newFixture(t)
	f.live()
	f.inline = map[string][]byte{"mug@example.com": pngOf(t, color.RGBA{200, 0, 0, 255})}
	f.email(f.now, "orders@shop.example.com", "Example Shop", "Order #1001 confirmed", "", orderHTML,
		"mx.google.com; dmarc=fail header.from=shop.example.com")
	f.scan()
	if len(f.orders()) != 0 || f.e.PendingPictures(context.Background()) != 0 {
		t.Fatal("no order, no picture")
	}
}

// A picture that failed before failures were logged is tried once more; failing again, it rests.
func TestAnOldFailedPictureIsTriedOnceMore(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.live()
	f.email(f.now, "auto-confirm@amazon.ca", "Amazon.ca", `Your Amazon.ca order of "Wool Socks"`,
		"Order # 702-1234567-7654321\nWool Socks\nOrder Total: CA$31.98", "", pass)
	f.scan()
	id := f.orders()[0].id
	// As an older version left it: failed, with no version.
	_ = f.st.SetSourceStateJSON(ctx, AccountID, picturesKey(id), pictures{Pics: []picture{
		{ImageRef: trk.ImageRef{URL: "https://m.media-amazon.com/images/I/71Wool.jpg"}, Source: "<m1@example.com>", Failed: true}}})
	if f.e.PendingPictures(ctx) != 1 {
		t.Fatal("due once more")
	}
	tries := 0
	fail := func(context.Context, string) ([]byte, error) { tries++; return nil, fmt.Errorf("HTTP 403") }
	f.e.FetchPictures(ctx, func(string, string) bool { return true }, fail, 10)
	f.e.FetchPictures(ctx, func(string, string) bool { return true }, fail, 10)
	if tries != 1 || f.e.PendingPictures(ctx) != 0 {
		t.Fatalf("tried %d", tries)
	}
	// Read again with its size parameter, the same picture is due under its new address.
	f.e.notePictures(ctx, id, &source{authed: true, native: "<m1@example.com>", domain: "amazon.ca",
		pics: []trk.ImageRef{{URL: "https://m.media-amazon.com/images/I/71Wool.jpg?width=200"}}})
	p := f.e.picturesOf(ctx, id)
	if len(p.Pics) != 1 || p.Pics[0].URL != "https://m.media-amazon.com/images/I/71Wool.jpg?width=200" || f.e.PendingPictures(ctx) != 1 {
		t.Fatalf("the same picture: %+v", p.Pics)
	}
}

// An AVIF picture (served as image/png) is kept as it is: alone it is the chat picture, which the
// phone decodes; next to a picture the core reads, the mosaic uses only that one.
func TestAnAVIFPictureIsThePhonesToRead(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.live()
	f.email(f.now, "auto-confirm@amazon.ca", "Amazon.ca", `Your Amazon.ca order of "Wool Socks"`,
		"Order # 702-1234567-7654321\nWool Socks\nOrder Total: CA$31.98", "", pass)
	f.scan()
	o := f.orders()[0]
	avif := append([]byte{0, 0, 0, 0x1c, 'f', 't', 'y', 'p', 'a', 'v', 'i', 'f'}, make([]byte, 64)...)
	png1 := pngOf(t, color.RGBA{0, 120, 0, 255})
	set := func(urls ...string) {
		var pics []picture
		for _, u := range urls {
			pics = append(pics, picture{ImageRef: trk.ImageRef{URL: u}, Source: "<m1@example.com>"})
		}
		_ = f.st.SetSourceStateJSON(ctx, AccountID, picturesKey(o.id), pictures{Pics: pics})
	}
	get := func(_ context.Context, u string) ([]byte, error) {
		if strings.HasSuffix(u, "a.png") {
			return avif, nil
		}
		return png1, nil
	}
	set("https://m.media-amazon.com/images/I/a.png")
	f.e.FetchPictures(ctx, func(string, string) bool { return true }, get, 10)
	p := f.e.picturesOf(ctx, o.id)
	if p.Pics[0].Blob == "" || f.avatar(o.conv) != p.Pics[0].Blob {
		t.Fatalf("the AVIF itself: %+v avatar %q", p.Pics, f.avatar(o.conv))
	}
	set("https://m.media-amazon.com/images/I/a.png", "https://m.media-amazon.com/images/I/b.png")
	f.e.FetchPictures(ctx, func(string, string) bool { return true }, get, 10)
	p = f.e.picturesOf(ctx, o.id)
	if a := f.avatar(o.conv); a == "" || a == p.Pics[0].Blob {
		t.Fatalf("the readable one makes the picture: %q", a)
	}
}

// A Live Update's large icon is the chat's picture, the one its hub row shows.
func TestALiveUpdateCarriesTheChatPicture(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.live()
	f.email(f.now, "mcinfo@ups.com", "UPS", "UPS Update: Out for delivery",
		"Tracking Number: "+upsNum+"\nYour package is out for delivery today.", "", upsAuth)
	f.scan()
	got := f.all()
	if len(got) != 1 || got[0].status != trk.StageOutForDelivery {
		t.Fatalf("out for delivery: %+v", got)
	}
	_ = f.st.SetConversationAvatar(ctx, got[0].conv, "mxc://test/mosaic1")
	live, err := f.e.LiveCandidates(ctx)
	if err != nil || len(live) != 1 || live[0].Avatar != "mxc://test/mosaic1" {
		t.Fatalf("live: %+v %v", live, err)
	}
}
