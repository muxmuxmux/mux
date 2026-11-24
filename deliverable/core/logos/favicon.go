package logos

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif" // icon formats a site may serve
	_ "image/jpeg"
	"image/png"
	"net/url"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Website icons (sender-logos.md "Website icons"): decoded from PNG, JPEG, GIF or ICO and re-encoded
// as a PNG of at most LogoPixels.

// ErrNoIcon means the site has no usable icon.
var ErrNoIcon = errors.New("no website icon")

// IconLinks returns the icon URLs a home page links (rel icon, shortcut icon, apple-touch-icon),
// resolved against base, keeping only https links on the page's own host or organisational domain.
// The largest declared size comes first.
func IconLinks(page []byte, base *url.URL) []string {
	type link struct {
		href string
		size int
	}
	var links []link
	z := html.NewTokenizer(bytes.NewReader(page))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		t := z.Token()
		if t.DataAtom == atom.Body {
			break
		}
		if t.DataAtom != atom.Link {
			continue
		}
		var rel, href, sizes string
		for _, a := range t.Attr {
			switch strings.ToLower(a.Key) {
			case "rel":
				rel = strings.ToLower(a.Val)
			case "href":
				href = strings.TrimSpace(a.Val)
			case "sizes":
				sizes = strings.ToLower(a.Val)
			}
		}
		isIcon := false
		for _, r := range strings.Fields(rel) {
			if r == "icon" || r == "apple-touch-icon" || r == "apple-touch-icon-precomposed" {
				isIcon = true
			}
		}
		if !isIcon || href == "" {
			continue
		}
		u, err := base.Parse(href)
		if err != nil || u.Scheme != "https" || !sameSite(u.Hostname(), base.Hostname()) {
			continue
		}
		size := 0
		if w, _, ok := strings.Cut(sizes, "x"); ok {
			for _, c := range w {
				if c < '0' || c > '9' {
					size = 0
					break
				}
				size = size*10 + int(c-'0')
			}
		}
		if strings.Contains(rel, "apple-touch-icon") && size == 0 {
			size = 180
		}
		links = append(links, link{u.String(), size})
	}
	// Largest first, stable.
	for i := 1; i < len(links); i++ {
		for j := i; j > 0 && links[j].size > links[j-1].size; j-- {
			links[j], links[j-1] = links[j-1], links[j]
		}
	}
	out := make([]string, 0, len(links))
	for _, l := range links {
		out = append(out, l.href)
	}
	return out
}

// sameSite reports whether two hosts are the same or share an organisational domain.
func sameSite(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	if a == b {
		return true
	}
	oa := OrgDomain(a)
	return oa != "" && oa == OrgDomain(b)
}

// DecodeIcon decodes a PNG, JPEG, GIF or ICO icon and re-encodes it as a PNG scaled down to at most
// LogoPixels on its long side.
func DecodeIcon(data []byte) ([]byte, error) {
	var img image.Image
	if isICO(data) {
		img = decodeICO(data)
	} else if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width*cfg.Height <= 4096*4096 {
		img, _, _ = image.Decode(bytes.NewReader(data))
	}
	if img == nil {
		return nil, ErrNoIcon
	}
	b := img.Bounds()
	if b.Dx() < 16 || b.Dy() < 16 {
		return nil, ErrNoIcon // too small to show as a picture
	}
	w, h := b.Dx(), b.Dy()
	if w > LogoPixels || h > LogoPixels {
		if w >= h {
			w, h = LogoPixels, max(1, h*LogoPixels/w)
		} else {
			w, h = max(1, w*LogoPixels/h), LogoPixels
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func isICO(d []byte) bool {
	return len(d) >= 6 && binary.LittleEndian.Uint16(d[0:]) == 0 && binary.LittleEndian.Uint16(d[2:]) == 1
}

// decodeICO returns the largest PNG or 32-bit bitmap entry of an ICO file, or nil.
func decodeICO(d []byte) image.Image {
	n := int(binary.LittleEndian.Uint16(d[4:]))
	var best image.Image
	bestSide := 0
	for i := 0; i < n && 6+16*(i+1) <= len(d); i++ {
		e := d[6+16*i:]
		size := int(binary.LittleEndian.Uint32(e[8:]))
		off := int(binary.LittleEndian.Uint32(e[12:]))
		if size <= 0 || off < 0 || off+size > len(d) || off+size < off {
			continue
		}
		body := d[off : off+size]
		var img image.Image
		if bytes.HasPrefix(body, []byte("\x89PNG")) {
			img, _ = png.Decode(bytes.NewReader(body))
		} else {
			img = decodeDIB32(body)
		}
		if img != nil && img.Bounds().Dx() > bestSide {
			best, bestSide = img, img.Bounds().Dx()
		}
	}
	return best
}

// decodeDIB32 decodes an ICO's 32 bits-per-pixel BITMAPINFOHEADER image (bottom-up, BGRA, with its
// height doubled for the AND mask).
func decodeDIB32(b []byte) image.Image {
	if len(b) < 40 || binary.LittleEndian.Uint32(b) < 40 {
		return nil
	}
	hdr := int(binary.LittleEndian.Uint32(b))
	w := int(int32(binary.LittleEndian.Uint32(b[4:])))
	h := int(int32(binary.LittleEndian.Uint32(b[8:]))) / 2
	bpp := binary.LittleEndian.Uint16(b[14:])
	comp := binary.LittleEndian.Uint32(b[16:])
	if bpp != 32 || comp != 0 || w <= 0 || h <= 0 || w > 512 || h > 512 || hdr > len(b) || hdr+w*h*4 > len(b) {
		return nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	px := b[hdr:]
	for y := 0; y < h; y++ {
		row := px[(h-1-y)*w*4:]
		for x := 0; x < w; x++ {
			o := img.PixOffset(x, y)
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = row[x*4+2], row[x*4+1], row[x*4], row[x*4+3]
		}
	}
	return img
}
