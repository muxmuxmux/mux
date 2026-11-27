package people

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/draw"

	"most/core/store"
)

// Synthetic textured scene, with distinct colours and details at several scales.
func avatarScene(side int, seed float64) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	channel := func(n float64) uint8 { return uint8(max(0, min(255, n))) }
	for y := range side {
		for x := range side {
			u, v := float64(x)/float64(side), float64(y)/float64(side)
			r := 127 + 73*math.Sin(9*u+5*v+seed) + 42*math.Cos(29*u-18*v+seed)
			g := 117 + 71*math.Cos(10*v-5*u+seed) + 32*math.Sin(40*u+19*v+seed)
			b := 137 + 66*math.Sin(18*(u+v)-seed) + 38*math.Cos(31*u-21*v+seed)
			img.SetNRGBA(x, y, color.NRGBA{R: channel(r), G: channel(g), B: channel(b), A: 255})
		}
	}
	return img
}

func encodeAvatar(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	var out bytes.Buffer
	var err error
	if quality == 0 {
		err = png.Encode(&out, img)
	} else {
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: quality})
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func transformedAvatar(t *testing.T, img image.Image, size, quality int) []byte {
	t.Helper()
	remote := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(remote, remote.Bounds(), img, img.Bounds(), draw.Src, nil)
	return encodeAvatar(t, remote, quality)
}

func TestAvatarFingerprintRealResizeAndJPEGReencode(t *testing.T) {
	img := avatarScene(186, 0)
	a, okA := fingerprintAvatar(encodeAvatar(t, img, 0))
	b, okB := fingerprintAvatar(transformedAvatar(t, img, 113, 73))
	c, okC := fingerprintAvatar(transformedAvatar(t, img, 77, 61))
	other, okOther := fingerprintAvatar(encodeAvatar(t, avatarScene(186, 3.5), 85))
	if !okA || !okB || !okC || !okOther {
		t.Fatalf("textured fixture was rejected: %t %t %t %t", okA, okB, okC, okOther)
	}
	if !closeAvatar(a, b) || !closeAvatar(a, c) {
		t.Fatal("resizing and re-encoding the same picture lost the match")
	}
	if closeAvatar(a, other) {
		t.Fatal("unrelated picture matched")
	}
}

func TestAvatarFingerprintRejectsLowInformationAndUnboundedInputs(t *testing.T) {
	solid := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	draw.Draw(solid, solid.Bounds(), &image.Uniform{C: color.NRGBA{R: 241, G: 212, B: 83, A: 255}}, image.Point{}, draw.Src)
	silhouette := image.NewNRGBA(solid.Bounds())
	draw.Draw(silhouette, silhouette.Bounds(), &image.Uniform{C: color.NRGBA{R: 146, G: 167, B: 195, A: 255}}, image.Point{}, draw.Src)
	for y := range 128 {
		for x := range 128 {
			if (x-64)*(x-64)+(y-44)*(y-44) < 23*23 || (x-64)*(x-64)+(y-117)*(y-117) < 44*44 {
				silhouette.SetNRGBA(x, y, color.NRGBA{R: 71, G: 90, B: 119, A: 255})
			}
		}
	}
	grey := image.NewGray(solid.Bounds())
	draw.Draw(grey, grey.Bounds(), avatarScene(128, 0), image.Point{}, draw.Src)
	transparent := avatarScene(128, 0)
	for y := 0; y < 90; y++ {
		for x := range 128 {
			i := transparent.PixOffset(x, y)
			transparent.Pix[i+3] = 80
		}
	}
	for name, raw := range map[string][]byte{
		"blank":        encodeAvatar(t, solid, 0),
		"silhouette":   encodeAvatar(t, silhouette, 72),
		"monochrome":   encodeAvatar(t, grey, 85),
		"transparent":  encodeAvatar(t, transparent, 0),
		"tiny":         encodeAvatar(t, avatarScene(12, 0), 0),
		"large canvas": encodeAvatar(t, image.NewGray(image.Rect(0, 0, 900, 800)), 0),
		"large file":   make([]byte, MaxSuggestionAvatarBytes+1),
		"invalid":      []byte("no image"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, ok := fingerprintAvatar(raw); ok {
				t.Fatal("invalid or low-information picture supplied evidence")
			}
		})
	}
}

func avatarTestHash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func TestAvatarIndexSuppressesRecompressedReuseAcrossPeople(t *testing.T) {
	img := avatarScene(186, 0)
	original := encodeAvatar(t, img, 0)
	copyA := transformedAvatar(t, img, 113, 73)
	copyB := transformedAvatar(t, img, 77, 61)
	data := map[string][]byte{
		avatarTestHash(original): original,
		avatarTestHash(copyA):    copyA,
		avatarTestHash(copyB):    copyB,
	}
	var reads int
	index := NewAvatarIndex(func(_ context.Context, hash string, limit int64) ([]byte, error) {
		reads++
		if limit != MaxSuggestionAvatarBytes {
			t.Fatalf("reader did not receive the intended cap: %d", limit)
		}
		return data[hash], nil
	})
	owners := sortedAvatarOwners([]avatarOwner{
		{avatarTestHash(original), 1}, {avatarTestHash(copyA), 1}, {avatarTestHash(copyB), 2},
	})
	if got := index.observe(owners); len(got) != 0 || reads != 0 {
		t.Fatal("foreground lookup opened a local image")
	}
	if changed, pending := index.Work(context.Background(), 1, time.Second); changed || !pending || reads != 1 {
		t.Fatalf("bounded partial index emitted a proposal: %t %t, %d reads", changed, pending, reads)
	}
	if changed, pending := index.Work(context.Background(), 4, time.Second); !changed || pending {
		t.Fatal("two current people did not get photo evidence")
	}
	if got := index.observe(owners); !slices.Equal(got, [][2]int64{{1, 2}}) || reads != 3 {
		t.Fatalf("several linked identities were counted as extra people: %v", got)
	}
	reinterpreted := sortedAvatarOwners(append(slices.Clone(owners), avatarOwner{avatarTestHash(copyA), 3}))
	if got := index.observe(reinterpreted); len(got) != 0 {
		t.Fatal("stale pair was exposed while a third owner was being reconciled")
	}
	if changed, pending := index.Work(context.Background(), 4, time.Second); changed || pending {
		t.Fatal("shared near-copy family supplied a suggestion")
	}
	if got := index.observe(reinterpreted); len(got) != 0 || reads != 3 {
		t.Fatalf("reused family remained visible or known content was reread: %v, %d reads", got, reads)
	}
}

func TestAvatarSuggestionsStayManualAndRespectSettingsAndDecisions(t *testing.T) {
	f := newFixture(t)
	img := avatarScene(186, 0)
	aRaw, bRaw := encodeAvatar(t, img, 0), transformedAvatar(t, img, 113, 73)
	aHash, bHash := avatarTestHash(aRaw), avatarTestHash(bRaw)
	data := map[string][]byte{aHash: aRaw, bHash: bRaw}
	reads := 0
	index := NewAvatarIndex(func(_ context.Context, key string, _ int64) ([]byte, error) {
		reads++
		return data[key], nil
	})
	f.e.AvatarIndex = index
	a := f.chatIdent("whatsapp:a", "whatsapp", "16135550101", "Alice Example")
	b := f.chatIdent("telegram:b", "telegram", "200", "Boris Sample")
	for _, p := range []struct {
		id   int64
		hash string
	}{{a, aHash}, {b, bHash}} {
		if err := f.s.SetIdentityAvatar(f.ctx, p.id, "mxc://most.local/"+p.hash); err != nil {
			t.Fatal(err)
		}
	}
	f.recompute()
	if reads != 0 || f.suggested(a, b) {
		t.Fatal("ordinary regroup synchronously loaded pictures")
	}
	refresh := func() {
		t.Helper()
		index.Work(f.ctx, 32, time.Second)
		if err := f.e.RefreshSuggestions(f.ctx); err != nil {
			t.Fatal(err)
		}
	}
	refresh()
	suggestions := f.e.Suggestions()
	if f.personOf(a) == f.personOf(b) || len(suggestions) != 1 ||
		suggestions[0].Reason != "Similar profile pictures" || suggestions[0].Score >= 0 {
		t.Fatalf("expected one low-ranked manual suggestion: %+v", suggestions)
	}
	if err := f.s.SetSuggestionSettings(f.ctx, store.SuggestionSettings{
		PeopleMode: store.PeopleSuggestionsStrict, IncludePossibleGroups: true,
	}); err != nil {
		t.Fatal(err)
	}
	refresh()
	if f.suggested(a, b) {
		t.Fatal("Stricter accepted a photo-only suggestion")
	}
	if err := f.s.SetSuggestionSettings(f.ctx, store.SuggestionSettings{
		PeopleMode: store.PeopleSuggestionsStandard, IncludePossibleGroups: true,
	}); err != nil {
		t.Fatal(err)
	}
	f.recompute()
	refresh()
	if _, err := f.e.Dismiss(f.ctx, suggestions[0].ID); err != nil {
		t.Fatal(err)
	}
	refresh()
	if f.suggested(a, b) {
		t.Fatal("refresh restored a dismissed photo suggestion")
	}
	merged, _, err := f.e.Merge(f.ctx, nil, []int64{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.e.Split(f.ctx, merged, []int64{b}); err != nil {
		t.Fatal(err)
	}
	refresh()
	if f.personOf(a) == f.personOf(b) || f.suggested(a, b) {
		t.Fatal("photo suggestion overrode the explicit split")
	}
}

func TestAvatarIndexRefusesNonLocalOrMismatchedContent(t *testing.T) {
	for _, ref := range []string{
		"https://example.com/photo.png",
		"content://photos/1",
		"mxc://elsewhere.test/" + strings.Repeat("0", 64),
		"mxc://most.local/" + strings.Repeat("z", 64),
	} {
		if h := avatarBlobHash(ref); h != "" {
			t.Fatalf("non-local content became a local lookup: %q", h)
		}
	}
	fakeHash := strings.Repeat("0", 64)
	data := encodeAvatar(t, avatarScene(186, 0), 0)
	idx := NewAvatarIndex(func(context.Context, string, int64) ([]byte, error) { return data, nil })
	owners := []avatarOwner{{fakeHash, 1}, {fakeHash, 2}}
	idx.observe(owners)
	if changed, pending := idx.Work(context.Background(), 1, time.Second); changed || pending || len(idx.observe(owners)) != 0 {
		t.Fatal("bytes whose content digest does not match their path supplied a suggestion")
	}
}

func TestAvatarExplicitRetryRevisitsUnavailableEvidence(t *testing.T) {
	img := avatarScene(186, 0)
	a, b := encodeAvatar(t, img, 0), transformedAvatar(t, img, 113, 73)
	ha, hb := avatarTestHash(a), avatarTestHash(b)
	data := map[string][]byte{ha: a}
	idx := NewAvatarIndex(func(_ context.Context, hash string, _ int64) ([]byte, error) {
		return data[hash], nil
	})
	owners := sortedAvatarOwners([]avatarOwner{{ha, 1}, {hb, 2}})
	idx.observe(owners)
	ctx := context.Background()
	idx.Work(ctx, 32, time.Second)
	if got := idx.observe(owners); len(got) != 0 {
		t.Fatal("unavailable image supplied evidence")
	}
	data[hb] = b
	idx.RetryUnavailable()
	idx.Work(ctx, 32, time.Second)
	if got := idx.observe(owners); !slices.Equal(got, [][2]int64{{1, 2}}) {
		t.Fatalf("retry did not use the newly available image: %v", got)
	}
}
