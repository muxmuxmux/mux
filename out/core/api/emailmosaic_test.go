package api

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"

	"most/core/store"
	trk "most/core/tracking"
)

func solidPNG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestEmailThreadMosaic (views.md "Hub rows"): an email thread with several other senders gets a
// mosaic of their pictures, newest sender first, a letter tile for a sender without a picture; it
// is shown on the hub row and in the chat header, kept while nothing changes, made again when a
// sender's picture changes, and removed when the thread becomes a person's.
func TestEmailThreadMosaic(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	_ = c.Store.UpsertAccount(ctx, &store.Account{ID: "gmail:1", Kind: "email", Network: "gmail"})
	red, blue, green := color.RGBA{0xe0, 0x10, 0x10, 0xff}, color.RGBA{0x10, 0x10, 0xe0, 0xff}, color.RGBA{0x10, 0xc0, 0x10, 0xff}
	pic := func(col color.RGBA) string {
		t.Helper()
		u, err := c.putPicture(solidPNG(t, col))
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	persons := map[string]int64{}
	sender := func(addr, name, avatar string) int64 {
		t.Helper()
		idn, _, err := c.Store.EnsureIdentity(ctx, "gmail", addr, name)
		if err != nil {
			t.Fatal(err)
		}
		res, err := c.Store.DB.Exec(`INSERT INTO most_person (display_name, avatar) VALUES (?, ?)`, name, avatar)
		if err != nil {
			t.Fatal(err)
		}
		pid, _ := res.LastInsertId()
		persons[addr] = pid
		if _, err = c.Store.DB.Exec(`INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'auto')`, pid, idn); err != nil {
			t.Fatal(err)
		}
		return idn
	}
	alice := sender("alice@mail.example", "Alice", pic(red))
	bob := sender("bob@mail.example", "Bob", "")
	carol := sender("carol@mail.example", "Carol", pic(blue))
	conv, _, err := c.Store.EnsureConversation(ctx, "<plan@mail.example>", "gmail:1", "email_thread")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Store.SetConversationThread(ctx, conv, "group", nil); err != nil {
		t.Fatal(err)
	}
	for i, it := range []*store.Item{
		{TS: 1000, SenderIdentityID: &alice}, {TS: 2000, SenderIdentityID: &bob},
		{TS: 2500, FromMe: true}, {TS: 3000, SenderIdentityID: &carol},
	} {
		it.AccountID, it.ConversationID, it.Kind, it.NativeID, it.Summary = "gmail:1", conv, "email", "<m"+string(rune('a'+i))+"@mail.example>", "plans"
		if _, err = c.Store.InsertItem(ctx, it, false); err != nil {
			t.Fatal(err)
		}
	}

	avatar := func() string {
		t.Helper()
		cv, err := c.Store.GetConversation(ctx, conv)
		if err != nil || cv == nil {
			t.Fatal(err)
		}
		return cv.Avatar
	}
	near := func(a color.Color, b color.RGBA) bool {
		r, g, bl, _ := a.RGBA()
		d := func(x uint32, y uint8) int { v := int(x>>8) - int(y); return v * v }
		return d(r, b.R)+d(g, b.G)+d(bl, b.B) < 40*40
	}
	cells := func() (left, topRight, bottomRight color.Color) {
		t.Helper()
		data, err := c.readPicture(avatar())
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		s := img.Bounds().Dx()
		if s != trk.PicturePixels || img.Bounds().Dy() != s {
			t.Fatalf("mosaic is %v", img.Bounds())
		}
		return img.At(s/4, s/2), img.At(s*3/4, 4), img.At(s*3/4, s*3/4)
	}

	if n := c.refreshEmailMosaics(ctx); n != 1 || avatar() == "" {
		t.Fatalf("first refresh changed %d, avatar %q", n, avatar())
	}
	// Three senders: the newest (Carol) is the left half, then Bob's letter tile, then Alice.
	l, tr, br := cells()
	if !near(l, blue) || !near(br, red) || near(tr, red) || near(tr, blue) {
		t.Fatalf("cells = %v %v %v", l, tr, br)
	}
	first := avatar()
	threads, err := c.Store.ListThreads(ctx, store.HubFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range threads {
		if th.ConversationID == conv && th.Avatar != first {
			t.Fatalf("hub row avatar = %q, want the mosaic", th.Avatar)
		}
	}
	if cv, _ := c.Store.GetConversation(ctx, conv); c.Store.ChatPicture(ctx, cv) != first {
		t.Fatal("the chat header does not show the mosaic")
	}
	// Nothing changed: kept as it is.
	if n := c.refreshEmailMosaics(ctx); n != 0 || avatar() != first {
		t.Fatalf("second refresh changed %d", n)
	}
	// Alice's picture changes: the mosaic is made again.
	if _, err = c.Store.DB.Exec(`UPDATE most_person SET avatar = ? WHERE id = ?`, pic(green), persons["alice@mail.example"]); err != nil {
		t.Fatal(err)
	}
	if n := c.refreshEmailMosaics(ctx); n != 1 || avatar() == first {
		t.Fatalf("after a picture change: changed %d", n)
	}
	if _, _, br = cells(); !near(br, green) {
		t.Fatalf("alice's cell = %v", br)
	}
	// A picture that could not be saved is made again at the next look.
	failWrites := func(on bool) {
		t.Helper()
		q := `DROP TRIGGER fail_avatar`
		if on {
			q = `CREATE TRIGGER fail_avatar BEFORE UPDATE OF avatar ON most_conversation BEGIN SELECT RAISE(ABORT, 'disk full'); END`
		}
		if _, err := c.Store.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	second := avatar()
	if _, err = c.Store.DB.Exec(`UPDATE most_person SET avatar = ? WHERE id = ?`, pic(blue), persons["alice@mail.example"]); err != nil {
		t.Fatal(err)
	}
	failWrites(true)
	if n := c.refreshEmailMosaics(ctx); n != 0 || avatar() != second {
		t.Fatalf("a failed write changed %d", n)
	}
	failWrites(false)
	if n := c.refreshEmailMosaics(ctx); n != 1 || avatar() == second {
		t.Fatalf("after a failed write: changed %d", n)
	}
	// The thread becomes a person's: the mosaic goes, also after a write that failed.
	pid := persons["carol@mail.example"]
	if err = c.Store.SetConversationThread(ctx, conv, "person", &pid); err != nil {
		t.Fatal(err)
	}
	failWrites(true)
	if n := c.refreshEmailMosaics(ctx); n != 0 || avatar() == "" {
		t.Fatalf("a failed removal changed %d", n)
	}
	failWrites(false)
	if n := c.refreshEmailMosaics(ctx); n != 1 || avatar() != "" {
		t.Fatalf("person thread: changed %d, avatar %q", n, avatar())
	}
}

func TestLetterTile(t *testing.T) {
	data, err := letterTile("Émile", 7)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != letterTilePixels {
		t.Fatalf("tile: %v %v", img.Bounds(), err)
	}
	// The letter is drawn, roughly centred: dark pixels in the middle half, none near the edges.
	dark, edge := 0, 0
	for y := 0; y < letterTilePixels; y++ {
		for x := 0; x < letterTilePixels; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r>>8 < 0x80 {
				if x < letterTilePixels/8 || x >= letterTilePixels*7/8 || y < letterTilePixels/16 || y >= letterTilePixels*15/16 {
					edge++
				} else {
					dark++
				}
			}
		}
	}
	if dark < 200 || edge > 0 {
		t.Fatalf("letter pixels: %d inside, %d at the edges", dark, edge)
	}
	if initialOf("Émile") != "É" || initialOf("  ") != "?" {
		t.Fatal("initials")
	}
}

// mosaicTileInk counts the dark pixels of a sender's letter tile.
func mosaicTileInk(t *testing.T, name string) int {
	t.Helper()
	data, err := letterTile(name, 1)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	ink := 0
	for y := 0; y < letterTilePixels; y++ {
		for x := 0; x < letterTilePixels; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r>>8 < 0x80 {
				ink++
			}
		}
	}
	return ink
}

// One letter is drawn at full size whatever its encoding; only a phone number's digits are smaller.
func TestLetterTileSizesAccentedInitialLikePlain(t *testing.T) {
	plain, accented, digits := mosaicTileInk(t, "Emile"), mosaicTileInk(t, "Émile"), mosaicTileInk(t, "+1 613-555-0188")
	if accented < plain {
		t.Fatalf("an accented initial has %d dark pixels, fewer than the plain letter's %d", accented, plain)
	}
	if plain == 0 || digits == 0 {
		t.Fatalf("empty tiles: letter %d, digits %d", plain, digits)
	}
}

func TestPhoneNumberInitials(t *testing.T) {
	for name, want := range map[string]string{
		"+1 613-555-0123":   "123",
		"(613) 555.0147":    "147",
		"+16135550199":      "199",
		"69877":             "6",
		"123456":            "1",
		"Alice 6135550123":  "A",
		"+1 613-555-0123 x": "1",
	} {
		if got := initialOf(name); got != want {
			t.Errorf("initialOf(%q) = %q, want %q", name, got, want)
		}
	}
	if !isPhoneTitle("+1 613-555-0123") || isPhoneTitle("69877") || isPhoneTitle("Bob") {
		t.Fatal("isPhoneTitle")
	}
	// Three digits fit the tile: dark pixels drawn, none near the edges.
	data, err := letterTile("+1 613-555-0188", 3)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	dark, edge := 0, 0
	for y := 0; y < letterTilePixels; y++ {
		for x := 0; x < letterTilePixels; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r>>8 < 0x80 {
				if x < letterTilePixels/8 || x >= letterTilePixels*7/8 || y < letterTilePixels/8 || y >= letterTilePixels*7/8 {
					edge++
				} else {
					dark++
				}
			}
		}
	}
	if dark < 200 || edge > 0 {
		t.Fatalf("digit pixels: %d inside, %d at the edges", dark, edge)
	}
}

func TestEmailMosaicRefreshScope(t *testing.T) {
	c, _ := newBareCore(t)
	ctx := c.ctx
	const account = "gmail:1"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: account, Kind: "email", Network: "gmail"}); err != nil {
		t.Fatal(err)
	}
	alice, _, err := c.Store.EnsureIdentity(ctx, "gmail", "alice@example.com", "Alice")
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err := c.Store.EnsureIdentity(ctx, "gmail", "bob@example.com", "Bob")
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for i := range 40 {
		thread, _, err := c.Store.EnsureConversation(ctx, fmt.Sprint(i), account, "email_thread")
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Store.SetConversationThread(ctx, thread, "group", nil); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, thread)
		for j, sender := range []int64{alice, bob} {
			it := &store.Item{ConversationID: thread, AccountID: account, Kind: "email", NativeID: fmt.Sprintf("%d-%d", i, j), TS: int64(j + 1), SenderIdentityID: &sender}
			if _, err := c.Store.InsertItem(ctx, it, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	c.queueEmailMosaics(ids[0])
	c.queueEmailMosaics(ids[0])
	c.queueEmailMosaics(ids[1])
	c.mosaic.timer.Load().Stop()
	all, scope := c.mosaic.takeScope()
	if all || len(scope) != 2 {
		t.Fatalf("arrival scope: all=%v, ids=%v", all, scope)
	}
	full, err := c.Store.EmailThreadSenders(ctx)
	if err != nil || len(full) != 40 {
		t.Fatalf("full sender groups: %d (%v)", len(full), err)
	}
	affected, err := c.Store.EmailThreadSenders(ctx, scope...)
	if err != nil || len(affected) != 2 {
		t.Fatalf("scoped sender groups: %d (%v)", len(affected), err)
	}
	if n := c.refreshEmailMosaics(ctx, scope...); n != 2 {
		t.Fatalf("scoped refresh changed %d", n)
	}
	if n := c.refreshEmailMosaics(ctx); n != 38 {
		t.Fatalf("global refresh changed %d", n)
	}
	if err := c.Store.SetConversationThread(ctx, ids[0], "person", nil); err != nil {
		t.Fatal(err)
	}
	if n := c.refreshEmailMosaics(ctx, ids[0]); n != 1 {
		t.Fatalf("scoped cleanup changed %d", n)
	}
	if n := c.refreshEmailMosaics(ctx); n != 0 {
		t.Fatalf("settled global refresh changed %d", n)
	}
}
