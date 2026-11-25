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
	"sort"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Website icons (sender-logos.md "Website icons"): found on the home page, decoded from PNG, JPEG,
// GIF, ICO or a safe SVG and re-encoded as a PNG of at most LogoPixels.

// ErrNoIcon means the site has no usable icon.
var ErrNoIcon = errors.New("no website icon")

// Icon kinds a home page can link.
const (
	IconApple = "apple-touch-icon"
	IconLink  = "icon"
	IconMask  = "mask-icon"
	IconOG    = "og:image" // og:image or itemprop="image"
)

// MinIconSide is the smallest side, in pixels, of a website icon that counts as sharp.
const MinIconSide = 96

// IconCandidate is one icon a home page links.
type IconCandidate struct {
	URL  string
	Kind string
	// Size is the declared side in pixels: from sizes="NxN", 180 for an apple-touch-icon without
	// sizes, LogoPixels for an SVG or sizes="any", 0 when unknown.
	Size int
	// SVG is true for an image/svg+xml link or a .svg path.
	SVG bool
}

// trackingParams are query parameters that only track a visit; they are dropped from icon URLs. A
// trailing "_" matches a prefix.
var trackingParams = []string{"utm_", "fbclid", "gclid", "dclid", "msclkid", "mc_eid", "mc_cid", "_ga", "_gl", "yclid", "igshid"}

// cleanURL drops tracking query parameters and the fragment, keeping any other parameter (a version
// a site uses for caching).
func cleanURL(u *url.URL) {
	u.Fragment = ""
	if u.RawQuery == "" {
		return
	}
	q := u.Query()
	for k := range q {
		lk := strings.ToLower(k)
		for _, t := range trackingParams {
			if lk == t || (strings.HasSuffix(t, "_") && strings.HasPrefix(lk, t)) {
				q.Del(k)
			}
		}
	}
	u.RawQuery = q.Encode()
}

// iconRank orders kinds at equal size: an apple-touch-icon, an SVG icon, another icon, a mask icon,
// og:image.
func iconRank(kind string, svg bool) int {
	switch {
	case kind == IconApple:
		return 0
	case kind == IconLink && svg:
		return 1
	case kind == IconLink:
		return 2
	case kind == IconMask:
		return 3
	}
	return 4
}

// IconCandidates returns the icons a home page's head links: rel icon (and shortcut icon),
// apple-touch-icon and mask-icon links, and the og:image or itemprop="image" meta. It keeps only https URLs on the
// page's own host or organisational domain, without tracking parameters, and drops a link whose
// declared sizes are all non-square. The largest declared size comes first; at equal size, in
// iconRank order.
func IconCandidates(page []byte, base *url.URL) []IconCandidate {
	var out []IconCandidate
	seen := map[string]bool{}
	add := func(href, kind, sizes, typ string) {
		href = strings.TrimSpace(href)
		u, err := base.Parse(href)
		if href == "" || err != nil || u.Scheme != "https" || !sameSite(u.Hostname(), base.Hostname()) {
			return
		}
		cleanURL(u)
		c := IconCandidate{URL: u.String(), Kind: kind,
			SVG: strings.Contains(typ, "svg") || strings.HasSuffix(strings.ToLower(u.Path), ".svg")}
		for _, sz := range strings.Fields(sizes) {
			if sz == "any" {
				c.Size = max(c.Size, LogoPixels)
				continue
			}
			w, h, ok := strings.Cut(sz, "x")
			wi, hi := atoiSmall(w), atoiSmall(h)
			if ok && wi > 0 && wi == hi {
				c.Size = max(c.Size, wi)
			}
		}
		if sizes != "" && c.Size == 0 {
			return // only non-square sizes declared
		}
		if c.SVG && c.Size == 0 {
			c.Size = LogoPixels
		}
		if kind == IconApple && c.Size == 0 {
			c.Size = 180
		}
		if !seen[c.URL] {
			seen[c.URL] = true
			out = append(out, c)
		}
	}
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
		attr := map[string]string{}
		for _, a := range t.Attr {
			attr[strings.ToLower(a.Key)] = a.Val
		}
		switch t.DataAtom {
		case atom.Link:
			kind := ""
			for _, r := range strings.Fields(strings.ToLower(attr["rel"])) {
				switch r {
				case "apple-touch-icon", "apple-touch-icon-precomposed":
					kind = IconApple
				case "mask-icon":
					if kind == "" {
						kind = IconMask
					}
				case "icon":
					if kind == "" {
						kind = IconLink
					}
				}
			}
			if kind != "" {
				add(attr["href"], kind, strings.ToLower(attr["sizes"]), strings.ToLower(attr["type"]))
			}
		case atom.Meta:
			prop := strings.ToLower(attr["property"])
			if prop == "" {
				prop = strings.ToLower(attr["name"])
			}
			// og:image, and the schema.org image a page names with itemprop="image"; both
			// count only when square (Favicon checks the decoded image).
			if prop == "og:image" || prop == "og:image:secure_url" || strings.EqualFold(attr["itemprop"], "image") {
				add(attr["content"], IconOG, "", "")
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Size != out[j].Size {
			return out[i].Size > out[j].Size
		}
		return iconRank(out[i].Kind, out[i].SVG) < iconRank(out[j].Kind, out[j].SVG)
	})
	return out
}

// IconLinks returns the URLs of IconCandidates, in its order.
func IconLinks(page []byte, base *url.URL) []string {
	cs := IconCandidates(page, base)
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.URL)
	}
	return out
}

func atoiSmall(s string) int {
	if s == "" || len(s) > 5 {
		return 0
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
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

// DecodedIcon is a decoded website icon: its PNG and its source size.
type DecodedIcon struct {
	PNG []byte
	// Width and Height are the source image's, before scaling; an SVG reports LogoPixels.
	Width, Height int
	SVG           bool
}

// Square reports whether the source is square, within 2%.
func (d DecodedIcon) Square() bool {
	return d.Width > 0 && d.Height > 0 && absInt(d.Width-d.Height)*50 <= max(d.Width, d.Height)
}

// Side is the source's shorter side.
func (d DecodedIcon) Side() int { return min(d.Width, d.Height) }

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// DecodeIcon decodes a website icon and returns its PNG (see DecodeAnyIcon).
func DecodeIcon(data []byte) ([]byte, error) {
	d, err := DecodeAnyIcon(data)
	if err != nil {
		return nil, err
	}
	return d.PNG, nil
}

// DecodeAnyIcon decodes a PNG, JPEG, GIF or ICO icon, or an SVG that passes CheckSVG (rasterised by
// RasterizeSVG; any other SVG is skipped), and re-encodes it as a PNG scaled down to at most
// LogoPixels on its long side.
func DecodeAnyIcon(data []byte) (DecodedIcon, error) {
	if looksSVG(data) {
		out, err := RasterizeSVG(data)
		if err != nil {
			return DecodedIcon{}, ErrNoIcon
		}
		return DecodedIcon{PNG: out, Width: LogoPixels, Height: LogoPixels, SVG: true}, nil
	}
	var img image.Image
	if isICO(data) {
		img = decodeICO(data)
	} else if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width*cfg.Height <= 4096*4096 {
		img, _, _ = image.Decode(bytes.NewReader(data))
	}
	if img == nil {
		return DecodedIcon{}, ErrNoIcon
	}
	b := img.Bounds()
	if b.Dx() < 16 || b.Dy() < 16 {
		return DecodedIcon{}, ErrNoIcon // too small to show as a picture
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
		return DecodedIcon{}, err
	}
	return DecodedIcon{PNG: buf.Bytes(), Width: b.Dx(), Height: b.Dy()}, nil
}

// looksSVG reports whether data starts like an SVG document.
func looksSVG(data []byte) bool {
	head := bytes.ToLower(data[:min(len(data), 1024)])
	return bytes.Contains(head, []byte("<svg")) && !bytes.Contains(head, []byte("<html"))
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
