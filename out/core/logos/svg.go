package logos

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"reflect"
	"regexp"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
)

// SVG Tiny PS checking and rasterising (sender-logos.md "Rendering the SVG"). The core draws the
// logo itself, so the app only ever sees a PNG.

// MaxSVGBytes is the largest logo accepted, BIMI's limit for SVG Tiny PS.
const MaxSVGBytes = 32 << 10

// LogoPixels is the side of the rasterised logo.
const LogoPixels = 256

// maxSVGElements bounds the drawing work of one logo.
const maxSVGElements = 4000

// maxSVGUseBytes bounds the attributes read again through <use>.
const maxSVGUseBytes = 1 << 20

// ErrUnsafeSVG means the SVG is not a safe SVG Tiny PS document.
var ErrUnsafeSVG = errors.New("the logo is not a safe SVG Tiny PS document")

// forbidden elements: scripts, foreign content, raster or external content, animation, interaction.
var forbiddenSVG = map[string]bool{
	"script": true, "foreignobject": true, "image": true, "iframe": true, "embed": true, "object": true,
	"video": true, "audio": true, "animate": true, "animatemotion": true, "animatetransform": true,
	"animatecolor": true, "set": true, "discard": true, "handler": true, "listener": true, "a": true,
	"switch": true, "font-face-uri": true, "cursor": true, "feimage": true,
}

// xmlDecl matches an XML declaration's encoding pseudo-attribute.
var xmlDecl = regexp.MustCompile(`^(\xef\xbb\xbf)?(<\?xml[^>]*?\bencoding\s*=\s*)(["'])([A-Za-z0-9._-]+)(["'])`)

// svgUTF8 transcodes a logo to UTF-8 by its XML declaration, and declares it UTF-8: UTF-8 and ASCII
// stay as they are, ISO-8859-1 (Latin-1) and windows-1252 are transcoded, any other encoding is
// refused. Only the check and the drawing read the result; the certificate's hash covers the bytes
// as fetched.
func svgUTF8(svg []byte) ([]byte, error) {
	m := xmlDecl.FindSubmatchIndex(svg)
	if m == nil {
		return svg, nil
	}
	var dec *encoding.Decoder
	switch strings.ToLower(string(svg[m[8]:m[9]])) {
	case "utf-8", "utf8", "us-ascii", "ascii":
		return svg, nil
	case "iso-8859-1", "iso8859-1", "iso_8859-1", "latin1", "latin-1", "l1":
		dec = charmap.ISO8859_1.NewDecoder()
	case "windows-1252", "cp1252":
		dec = charmap.Windows1252.NewDecoder()
	default:
		return nil, fmt.Errorf("%w: charset %q", ErrUnsafeSVG, svg[m[8]:m[9]])
	}
	out, err := dec.Bytes(svg)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsafeSVG, err)
	}
	// The declaration is ASCII in both encodings, so it sits at the same place after transcoding.
	return append(append(append([]byte(nil), out[:m[8]]...), "UTF-8"...), out[m[9]:]...), nil
}

// CheckSVG accepts only a self-contained SVG document: an <svg> root, no DOCTYPE or entities, no
// forbidden element, no event attribute and no reference outside the document.
func CheckSVG(svg []byte) error {
	if len(svg) == 0 || len(svg) > MaxSVGBytes {
		return fmt.Errorf("%w: size %d", ErrUnsafeSVG, len(svg))
	}
	svg, err := svgUTF8(svg)
	if err != nil {
		return err
	}
	dec := xml.NewDecoder(bytes.NewReader(svg))
	dec.Strict = true
	dec.CharsetReader = func(label string, r io.Reader) (io.Reader, error) {
		// svgUTF8 has already transcoded the document and declared it UTF-8.
		return nil, fmt.Errorf("charset %q", label)
	}
	depth, elements, root := 0, 0, false
	uses := svgUses{defs: map[string][]svgDef{}, elements: maxSVGElements, bytes: maxSVGUseBytes}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return fmt.Errorf("%w: %v", ErrUnsafeSVG, err)
		}
		switch t := tok.(type) {
		case xml.Directive:
			return fmt.Errorf("%w: a DOCTYPE or entity declaration", ErrUnsafeSVG)
		case xml.ProcInst:
			if t.Target != "xml" {
				return fmt.Errorf("%w: processing instruction %q", ErrUnsafeSVG, t.Target)
			}
		case xml.StartElement:
			elements++
			if elements > maxSVGElements {
				return fmt.Errorf("%w: too many elements", ErrUnsafeSVG)
			}
			name := strings.ToLower(t.Name.Local)
			if depth == 0 {
				if name != "svg" || root {
					return fmt.Errorf("%w: root <%s>", ErrUnsafeSVG, t.Name.Local)
				}
				root = true
			}
			depth++
			if forbiddenSVG[name] {
				return fmt.Errorf("%w: <%s>", ErrUnsafeSVG, t.Name.Local)
			}
			for _, a := range t.Attr {
				an := strings.ToLower(a.Name.Local)
				if strings.HasPrefix(an, "on") {
					return fmt.Errorf("%w: event attribute %s", ErrUnsafeSVG, a.Name.Local)
				}
				if an == "href" && !strings.HasPrefix(strings.TrimSpace(a.Value), "#") {
					return fmt.Errorf("%w: external reference", ErrUnsafeSVG)
				}
				if externalURL(a.Value) {
					return fmt.Errorf("%w: external url()", ErrUnsafeSVG)
				}
			}
			if !uses.start(t) {
				return fmt.Errorf("%w: <use> references loop or repeat too often", ErrUnsafeSVG)
			}
		case xml.EndElement:
			depth--
			uses.end(t.Name.Local)
		case xml.CharData:
			if depth > 0 && (externalURL(string(t)) || strings.Contains(strings.ToLower(string(t)), "@import")) {
				return fmt.Errorf("%w: external reference in text or style", ErrUnsafeSVG)
			}
		}
	}
	if !root {
		return fmt.Errorf("%w: no <svg> root", ErrUnsafeSVG)
	}
	return nil
}

// svgUses follows how oksvg stores definitions and expands <use>, which it does recursively and
// without a limit, and spends a budget on every definition a document would draw that way. Where
// oksvg stops early on a bad attribute, the count goes on, so it is never too low.
type svgUses struct {
	inDefs, inGradient bool
	current            []svgDef // the definition being stored, keyed by its first element's id
	defs               map[string][]svgDef
	elements, bytes    int // what is left of the budget
}

// svgDef is one stored element of a definition; oksvg stores a group's end as "endg".
type svgDef struct {
	id, tag, href string
	size          int
}

// svgDrawn are the elements oksvg draws; expanding a definition ends at any other.
var svgDrawn = map[string]bool{
	"svg": true, "g": true, "line": true, "stop": true, "rect": true, "circle": true, "ellipse": true,
	"polyline": true, "polygon": true, "path": true, "desc": true, "defs": true, "style": true,
	"title": true, "linearGradient": true, "radialGradient": true, "use": true, "endg": true,
}

// start reads an element's start and reports false when the document's <use> budget is spent.
func (u *svgUses) start(t xml.StartElement) bool {
	d := svgDef{tag: t.Name.Local}
	for _, a := range t.Attr {
		d.size += len(a.Name.Local) + len(a.Value)
		switch a.Name.Local {
		case "id":
			d.id = a.Value
		case "href":
			d.href = a.Value
		}
	}
	gradient := d.tag == "linearGradient" || d.tag == "radialGradient"
	if u.inDefs && !gradient && !u.inGradient {
		if d.id != "" {
			u.store()
		}
		u.current = append(u.current, d)
		return true
	}
	switch {
	case gradient:
		u.inGradient = true
	case d.tag == "defs":
		u.inDefs = true
	case d.tag == "use":
		return u.expand(d.href)
	}
	return true
}

func (u *svgUses) end(tag string) {
	switch tag {
	case "g":
		if u.inDefs {
			u.current = append(u.current, svgDef{tag: "endg"})
		}
	case "defs":
		u.store()
		u.inDefs = false
	case "linearGradient", "radialGradient":
		u.inGradient = false
	}
}

func (u *svgUses) store() {
	if len(u.current) > 0 {
		u.defs[u.current[0].id] = u.current
		u.current = nil
	}
}

// expand spends the budget on the definition a <use> draws, and on those it draws in turn.
func (u *svgUses) expand(href string) bool {
	id, ok := strings.CutPrefix(href, "#")
	if !ok {
		return true
	}
	for _, d := range u.defs[id] {
		u.elements--
		u.bytes -= d.size
		// A <defs> drawn through <use> would change how the rest of the document is read.
		if u.elements < 0 || u.bytes < 0 || d.tag == "defs" {
			return false
		}
		if !svgDrawn[d.tag] {
			break
		}
		if d.tag == "use" && !u.expand(d.href) {
			return false
		}
	}
	return true
}

// externalURL reports a CSS url(...) that does not point inside the document.
func externalURL(s string) bool {
	l := strings.ToLower(s)
	for {
		i := strings.Index(l, "url(")
		if i < 0 {
			return false
		}
		arg := strings.TrimLeft(l[i+4:], " \t\r\n'\"")
		if !strings.HasPrefix(arg, "#") {
			return true
		}
		l = l[i+4:]
	}
}

// RasterizeSVG checks an SVG and draws it as a LogoPixels square PNG, keeping its aspect ratio.
func RasterizeSVG(svg []byte) (out []byte, err error) {
	if err = CheckSVG(svg); err != nil {
		return nil, err
	}
	if svg, err = svgUTF8(svg); err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("%w: drawing failed", ErrUnsafeSVG)
		}
	}()
	icon, err := oksvg.ReadIconStream(bytes.NewReader(normalizeSVGArcs(svg)), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsafeSVG, err)
	}
	w, h := icon.ViewBox.W, icon.ViewBox.H
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("%w: no size", ErrUnsafeSVG)
	}
	side := float64(LogoPixels)
	tw, th := logoAvatarFrame(w, h, side)
	// Convert the view-box origin to zero before scaling into the centered avatar frame.
	icon.Transform = rasterx.Identity.Translate((side-tw)/2, (side-th)/2).Scale(tw/w, th/h).
		Translate(-icon.ViewBox.X, -icon.ViewBox.Y)
	img := image.NewRGBA(image.Rect(0, 0, LogoPixels, LogoPixels))
	scanner := &boundedScanner{ScannerGV: rasterx.NewScannerGV(LogoPixels, LogoPixels, img, img.Bounds()), left: maxSVGWork}
	for i := range icon.SVGPaths {
		p := &icon.SVGPaths[i]
		scanner.stops = max(scanner.stops, gradientStops(p, "fillerColor"), gradientStops(p, "linerColor"))
		p.DashOffset = shortDashOffset(p.Dash, p.DashOffset)
	}
	icon.Draw(rasterx.NewDasher(LogoPixels, LogoPixels, scanner), 1)
	var buf bytes.Buffer
	if err = png.Encode(&buf, fitTransparentLogo(img)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// gradientStops counts the stops of the gradient a path is filled or stroked with. It reads the
// path's own copy, in a private field: the document's gradients are kept by id, so a second one
// with the same id would hide the one drawn.
func gradientStops(p *oksvg.SvgPath, field string) int {
	c := reflect.ValueOf(p.PathStyle).FieldByName(field).Elem()
	if c.Kind() != reflect.Struct || c.Type() != reflect.TypeFor[rasterx.Gradient]() {
		return 0
	}
	return c.FieldByName("Stops").Len()
}

// maxSVGWork bounds the drawing of one logo, in pixels visited: a hundred times what a detailed
// logo needs, and a few seconds of work.
const maxSVGWork = 1 << 30

// boundedScanner draws like ScannerGV and panics, which RasterizeSVG reports as a failed drawing,
// once the document has cost more than maxSVGWork: the library itself draws any number of dashes
// and walks every pixel a line crosses, visible or not.
type boundedScanner struct {
	*rasterx.ScannerGV
	at       fixed.Point26_6
	stops    int // the most stops of any gradient, searched for every pixel it fills
	gradient bool
	left     int64
}

func (s *boundedScanner) spend(n int64) {
	if s.left -= n; s.left < 0 {
		panic("the logo takes too much drawing")
	}
}

func (s *boundedScanner) Start(a fixed.Point26_6) {
	s.at = a
	s.ScannerGV.Start(a)
}

func (s *boundedScanner) Line(b fixed.Point26_6) {
	a := s.at
	s.at = b
	// The rasteriser steps through the rows from the line's top to the image's bottom, and through
	// the columns the line crosses.
	x0, x1 := int64(min(a.X, b.X))>>6, int64(max(a.X, b.X))>>6
	y0, y1 := int64(min(a.Y, b.Y))>>6, int64(max(a.Y, b.Y))>>6
	cost := 64 + x1 - x0 + max(0, min(y1, LogoPixels)-y0)
	// Its 32-bit coordinates wrap this far out, and one row can then cross all of them.
	if x0 < -1<<21 || x1 > 1<<21 {
		cost += 1 << 23
	}
	s.spend(cost)
	s.ScannerGV.Line(b)
}

func (s *boundedScanner) SetColor(c any) {
	_, s.gradient = c.(rasterx.ColorFunc)
	s.ScannerGV.SetColor(c)
}

func (s *boundedScanner) Draw() {
	cost := int64(LogoPixels * LogoPixels)
	if s.gradient {
		cost *= int64(8 + s.stops)
	}
	s.spend(cost)
	s.ScannerGV.Draw()
}

// shortDashOffset is the offset into a dash pattern that starts a line in the same place without
// the whole repeats the library would otherwise step through one dash at a time.
func shortDashOffset(dashes []float64, offset float64) float64 {
	// The library's own 1/64 units; dashes and gaps swap on every repeat of an odd pattern.
	repeat := int64(0)
	for _, d := range dashes {
		repeat += 2 * int64(max(0, fixed.Int26_6(d*64)))
	}
	at := int64(fixed.Int26_6(offset * 64))
	if repeat == 0 || at <= repeat {
		return offset
	}
	return float64((at-1)%repeat+1) / 64
}

func logoAvatarFrame(width, height, side float64) (float64, float64) {
	if width == height {
		return side, side
	}
	// Fit the non-square artwork's diagonal into the avatar circle.
	ratio := side / math.Hypot(width, height)
	return width * ratio, height * ratio
}
