package tracking

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// A fictional shop email: a logo, a banner, a spacer, a tracking pixel and social icons around two
// item rows, one picture remote with a per-recipient query, one embedded.
const pictureEmail = `<html><body>
<table><tr><td><img src="https://www.amazon.ca/logo.png" alt="Amazon.ca" width="120" height="40"></td></tr></table>
<img src="https://m.media-amazon.com/images/G/15/banner_holiday.jpg" width="640" height="200" alt="">
<img src="https://www.amazon.ca/gp/r.html?o=1" width="1" height="1">
<img src="https://m.media-amazon.com/images/spacer.gif" width="1" height="1">
<table>
<tr><td><img src="https://m.media-amazon.com/images/I/71Wool.jpg?uid=alice%40example.com&amp;r=7" width="100" height="100"></td>
    <td>Wool Socks<br>Quantity: 2<br>CA$31.98</td></tr>
<tr><td><img src="cid:item2@example.com" width="100" height="100"></td><td>Travel Mug<br>CA$18.00</td></tr>
<tr><td><img src="https://tracker.example.net/p/thumb.jpg" width="100" height="100"></td><td>Pocket Knife<br>CA$9.00</td></tr>
</table>
<a href="https://facebook.com/x"><img src="https://m.media-amazon.com/images/G/15/social/facebook.png" width="24" height="24"></a>
</body></html>`

func TestProductImagesPickTheItemRows(t *testing.T) {
	in := Input{HTML: pictureEmail, From: "auto-confirm@amazon.ca", Domain: "amazon.ca"}
	got := ProductImages(&in, []string{"Wool Socks", "Travel Mug"}, []string{"alice@example.com"})
	if len(got) != 2 {
		t.Fatalf("two item pictures: %+v", got)
	}
	// The query is dropped: it named the recipient.
	if got[0].URL != "https://m.media-amazon.com/images/I/71Wool.jpg" || got[1].CID != "item2@example.com" {
		t.Fatalf("pictures: %+v", got)
	}
}

func TestPictureAddresses(t *testing.T) {
	for _, c := range []struct {
		src  string
		ok   bool
		want string
	}{
		{"https://cdn.shop.example.com/products/mug.jpg?v=12", true, "https://cdn.shop.example.com/products/mug.jpg"},
		{"http://cdn.shop.example.com/products/mug.jpg", false, ""},
		{"https://images.other.example.org/mug.jpg", false, ""},
		{"https://cdn.shop.example.com/u/alice%40example.com/mug.jpg", false, ""},
		{"https://cdn.shop.example.com/o/aGVsbG8taGVsbG8taGVsbG8taGVsbG8taGVsbG8taGVsbG8/mug.jpg", false, ""},
		{"https://cdn.shopify.com/s/files/1/0000/0001/products/mug.jpg?v=3", true, "https://cdn.shopify.com/s/files/1/0000/0001/products/mug.jpg"},
	} {
		ref, ok := cleanImage(c.src, "shop.example.com", "shopify", []string{"alice@example.com"})
		if ok != c.ok || ref.URL != c.want {
			t.Errorf("%s: %v %q", c.src, ok, ref.URL)
		}
	}
	// Another shop's email never reads Shopify's CDN unless it is a Shopify email.
	if _, ok := cleanImage("https://cdn.shopify.com/s/files/1/mug.jpg", "shop.example.com", "", nil); ok {
		t.Fatal("not this email's host")
	}
}

func TestMarkupImagesComeFirst(t *testing.T) {
	html := `<script type="application/ld+json">{"@context":"http://schema.org","@type":"Order","orderNumber":"1001",
		"acceptedOffer":{"@type":"Offer","itemOffered":{"@type":"Product","name":"Ground Coffee","image":"https://shop.example.com/img/coffee.jpg"}}}</script>
		<img src="https://shop.example.com/logo.png" width="200" height="60">`
	got := ProductImages(&Input{HTML: html, Domain: "shop.example.com"}, nil, nil)
	if len(got) != 1 || got[0].URL != "https://shop.example.com/img/coffee.jpg" || got[0].Alt != "Ground Coffee" {
		t.Fatalf("markup: %+v", got)
	}
}

func solid(t *testing.T, c color.Color, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestPictureMosaic(t *testing.T) {
	red, blue := solid(t, color.RGBA{255, 0, 0, 255}, 100, 60), solid(t, color.RGBA{0, 0, 255, 255}, 80, 80)
	at := func(pic []byte, x, y int) color.RGBA {
		img, err := png.Decode(bytes.NewReader(pic))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != PicturePixels {
			t.Fatalf("size %v", img.Bounds())
		}
		r, g, b, _ := img.At(x, y).RGBA()
		return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}
	}
	one, err := Picture([][]byte{red})
	if err != nil || at(one, 10, 10).R != 255 || at(one, 180, 180).R != 255 {
		t.Fatalf("one fills the square: %v", err)
	}
	two, _ := Picture([][]byte{red, blue})
	if at(two, 20, 100).R != 255 || at(two, 170, 100).B != 255 {
		t.Fatal("two split it")
	}
	four, _ := Picture([][]byte{red, blue, blue, red})
	if at(four, 20, 20).R != 255 || at(four, 170, 20).B != 255 || at(four, 20, 170).B != 255 || at(four, 170, 170).R != 255 {
		t.Fatal("a 2×2 mosaic")
	}
	if _, err := Picture([][]byte{[]byte("not a picture"), solid(t, color.White, 8, 8)}); err != ErrNoPicture {
		t.Fatal("unreadable and tiny pictures are left out")
	}
}
