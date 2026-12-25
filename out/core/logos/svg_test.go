package logos

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"most/core/logos/logostest"
)

func TestCheckSVG(t *testing.T) {
	if err := CheckSVG([]byte(logostest.SVG)); err != nil {
		t.Fatalf("a Tiny PS logo: %v", err)
	}
	local := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 10 10"><defs><linearGradient id="g"><stop offset="0" stop-color="#000"/></linearGradient></defs><rect width="10" height="10" fill="url(#g)"/><use xlink:href="#g"/></svg>`
	if err := CheckSVG([]byte(local)); err != nil {
		t.Fatalf("local references: %v", err)
	}
	for name, svg := range map[string]string{
		"script":           `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"event attribute":  `<svg xmlns="http://www.w3.org/2000/svg" onload="x()"></svg>`,
		"external href":    `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><use xlink:href="https://tracker.example/a.svg#x"/></svg>`,
		"external url()":   `<svg xmlns="http://www.w3.org/2000/svg"><rect style="fill:url(https://tracker.example/p.png)"/></svg>`,
		"style import":     `<svg xmlns="http://www.w3.org/2000/svg"><style>@import "https://tracker.example/a.css";</style></svg>`,
		"image":            `<svg xmlns="http://www.w3.org/2000/svg"><image href="data:image/png;base64,AAAA"/></svg>`,
		"foreignObject":    `<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><p>x</p></foreignObject></svg>`,
		"animation":        `<svg xmlns="http://www.w3.org/2000/svg"><rect><animate attributeName="x"/></rect></svg>`,
		"entity":           `<?xml version="1.0"?><!DOCTYPE svg [<!ENTITY x "y">]><svg xmlns="http://www.w3.org/2000/svg">&x;</svg>`,
		"not svg":          `<html></html>`,
		"too large":        `<svg xmlns="http://www.w3.org/2000/svg">` + strings.Repeat(" ", MaxSVGBytes) + `</svg>`,
		"malformed":        `<svg xmlns="http://www.w3.org/2000/svg"><rect></svg>`,
		"second root":      `<svg xmlns="http://www.w3.org/2000/svg"></svg><svg></svg>`,
		"processing instr": `<?xml-stylesheet href="https://tracker.example/a.css"?><svg xmlns="http://www.w3.org/2000/svg"></svg>`,
	} {
		if err := CheckSVG([]byte(svg)); !errors.Is(err, ErrUnsafeSVG) {
			t.Errorf("%s: %v, want rejected", name, err)
		}
	}
}

// TestSVGUseIsBounded (sender-logos.md "Rendering the SVG"): the drawing library follows <use>
// recursively, so a document whose references loop, or repeat a definition without end, is refused
// before it is drawn, and an ordinary logo drawn through <use> still draws.
func TestSVGUseIsBounded(t *testing.T) {
	const open = `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 10 10">`
	var doubling strings.Builder
	doubling.WriteString(`<defs><rect id="d0" width="1" height="1"/>`)
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&doubling, `<g id="d%d"><use href="#d%d"/><use href="#d%d"/></g>`, i, i-1, i-1)
	}
	doubling.WriteString(`<g id="end"/></defs><use href="#d40"/>`)
	long := `<defs><path id="p" d="M0 0` + strings.Repeat("L1 1", 5000) + `"/></defs>` + strings.Repeat(`<use href="#p"/>`, 200)
	for name, body := range map[string]string{
		"own reference":    `<defs><use id="a" href="#a"/><g id="b"/></defs><use href="#a"/>`,
		"loop of two":      `<defs><g id="a"><use xlink:href="#b"/></g><g id="b"><use xlink:href="#a"/></g></defs><use xlink:href="#a"/>`,
		"doubling":         doubling.String(),
		"long definition":  long,
		"loop in gradient": `<defs><use id="a" href="#a"/><linearGradient id="g"><use href="#a"/></linearGradient></defs><linearGradient><use href="#a"/></linearGradient>`,
		"used defs":        `<defs><defs id="a"/></defs><use href="#a"/>`,
	} {
		if err := CheckSVG([]byte(open + body + `</svg>`)); !errors.Is(err, ErrUnsafeSVG) || !strings.Contains(err.Error(), "<use>") {
			t.Errorf("%s: %v, want its <use> refused", name, err)
		}
	}

	used, err := RasterizeSVG([]byte(open + `<defs><g id="dot"><circle r="2" fill="#0a4"/></g><g id="pair"><use href="#dot"/><use href="#dot" x="4"/></g></defs>` +
		`<use href="#pair" x="3" y="5"/></svg>`))
	if err != nil {
		t.Fatalf("a logo drawn through <use>: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(used))
	if err != nil {
		t.Fatal(err)
	}
	visible := 0
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0x8000 {
				visible++
			}
		}
	}
	if visible < LogoPixels*LogoPixels/20 {
		t.Fatalf("only %d pixels drawn through <use>", visible)
	}
}

// TestSVGDrawingIsBounded (sender-logos.md "Rendering the SVG"): a small document whose dashes,
// coordinates or gradients would keep the drawing library busy for hours is refused, a dash offset of many
// repeats draws like its remainder, and an ordinary dashed logo still draws.
func TestSVGDrawingIsBounded(t *testing.T) {
	doc := func(body string) []byte {
		return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256">` + body + `</svg>`)
	}
	for name, body := range map[string]string{
		"tiny dashes":      `<path fill="none" stroke="#000" stroke-dasharray="0.02" d="` + strings.Repeat("M0 0H30000000", 200) + `"/>`,
		"far coordinates":  `<path d="M0 0` + strings.Repeat("L30000000 200L-30000000 0", 200) + `"/>`,
		"wrapping columns": `<path d="M4194303 0` + strings.Repeat("L4194305 256L4194303 0", 400) + `"/>`,
		"hidden gradient": `<linearGradient id="a">` + strings.Repeat(`<stop offset="1"/>`, 1000) + `</linearGradient>` +
			strings.Repeat(`<rect width="256" height="256" fill="url(#a)"/>`, 100) + `<linearGradient id="a"><stop offset="1"/></linearGradient>`,
	} {
		if _, err := RasterizeSVG(doc(body)); !errors.Is(err, ErrUnsafeSVG) {
			t.Errorf("%s: %v, want refused", name, err)
		}
	}
	dashed := func(offset string) []byte {
		out, err := RasterizeSVG(doc(`<path fill="none" stroke="#0a4" stroke-width="9" stroke-dasharray="20 7 5" stroke-dashoffset="` + offset + `" d="M20 20H230V230H20Z"/>`))
		if err != nil {
			t.Fatalf("dash offset %s: %v", offset, err)
		}
		return out
	}
	// The odd pattern repeats every 64 units, dashes and gaps included.
	if !bytes.Equal(dashed("11"), dashed("32000011")) {
		t.Fatal("a dash offset of many repeats draws differently from its remainder")
	}
	if bytes.Equal(dashed("11"), dashed("0")) {
		t.Fatal("the dash offset is ignored")
	}
	for _, c := range []struct{ offset, want float64 }{{0, 0}, {64, 64}, {65, 1}, {128, 64}, {-5, -5}} {
		if got := shortDashOffset([]float64{20, 7, 5}, c.offset); got != c.want {
			t.Errorf("shortDashOffset(%v) = %v, want %v", c.offset, got, c.want)
		}
	}
}

func TestRasterizeSVG(t *testing.T) {
	out, err := RasterizeSVG([]byte(logostest.SVG))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != LogoPixels || b.Dy() != LogoPixels {
		t.Fatalf("size %v", b)
	}
	// The corner is the green background, the centre the white circle.
	if r, g, _, a := img.At(5, 5).RGBA(); a == 0 || g <= r {
		t.Fatalf("corner = %v", img.At(5, 5))
	}
	if r, g, b, _ := img.At(128, 128).RGBA(); r < 0xf000 || g < 0xf000 || b < 0xf000 {
		t.Fatalf("centre = %v", img.At(128, 128))
	}
}

func TestTransparentSquareLogoFitsRoundAvatar(t *testing.T) {
	const fixture = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">
		<rect x="12" y="5" width="34" height="79" fill="#111111"/>
		<rect x="8" y="85" width="84" height="12" fill="#de8a18"/>
	</svg>`
	src := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for y := 5; y < 97; y++ {
		for x := 8; x < 92; x++ {
			switch {
			case y >= 85:
				src.SetRGBA(x, y, color.RGBA{R: 0xde, G: 0x8a, B: 0x18, A: 255})
			case y < 84 && x >= 12 && x < 46:
				src.SetRGBA(x, y, color.RGBA{R: 0x11, G: 0x11, B: 0x11, A: 255})
			}
		}
	}
	var raster bytes.Buffer
	if err := png.Encode(&raster, src); err != nil {
		t.Fatal(err)
	}
	for name, input := range map[string][]byte{"SVG": []byte(fixture), "PNG": raster.Bytes()} {
		t.Run(name, func(t *testing.T) {
			result, err := DecodeAnyIcon(input)
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(result.PNG))
			if err != nil {
				t.Fatal(err)
			}
			side := img.Bounds().Dx()
			black, orange := 0, 0
			for y := range side {
				for x := range side {
					r, _, _, a := img.At(x, y).RGBA()
					if a < 0x2000 {
						continue
					}
					dx, dy := 2*x+1-side, 2*y+1-side
					if dx*dx+dy*dy > side*side {
						t.Fatalf("round avatar cuts visible artwork at %v", image.Pt(x, y))
					}
					if r > 0x6000 {
						orange++
					} else {
						black++
					}
				}
			}
			if black < side*side/12 || orange < side*side/25 {
				t.Fatalf("artwork lost or too small: %d dark, %d accent pixels", black, orange)
			}
		})
	}
}

func TestRasterizeSVGCompactArcFlags(t *testing.T) {
	const prefix = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><path aria-label="Keep d='literal'" fill="#123abc" d='`
	const suffix = `'/></svg>`
	const compact = "M20 50a30 30 0 0160 0 30 30 0 01-60 0z"
	const spaced = "M20 50a30 30 0 0 1 60 0 30 30 0 0 1 -60 0z"
	want, err := RasterizeSVG([]byte(prefix + spaced + suffix))
	if err != nil {
		t.Fatal(err)
	}
	got, err := RasterizeSVG([]byte(prefix + compact + suffix))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("compact arcs rendered differently from their separated form")
	}
}

func TestRasterizeSVGRepeatedArcs(t *testing.T) {
	const prefix = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><rect width="100" height="100" fill="#fff"/><path fill="#238246" d="`
	const suffix = `"/></svg>`
	for _, tc := range []struct{ name, implicit, explicit string }{
		{"absolute", "M10 46A26 17 15 0 1 58 37 15 28 -20 1 0 83 70Z", "M10 46A26 17 15 0 1 58 37A15 28 -20 1 0 83 70Z"},
		{"relative", "M10 46a26 17 15 0148 -9,15 28 -20 1025 33Z", "M10 46a26 17 15 0 1 48 -9a15 28 -20 1 0 25 33Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, err := RasterizeSVG([]byte(prefix + tc.explicit + suffix))
			if err != nil {
				t.Fatal(err)
			}
			got, err := RasterizeSVG([]byte(prefix + tc.implicit + suffix))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatal("repeated arcs rendered differently from explicit arc commands")
			}
		})
	}
}

func TestNormalizePathArcsKeepsCoordinatesAndSeparators(t *testing.T) {
	for _, tc := range []struct{ before, want string }{
		{"M1 2A3 4 5 10.6.8Z", "M1 2A 3 4 5 1 0 .6 .8Z"},
		{"a1e2 2 -3 017e-1-8", "a 1e2 2 -3 0 1 7e-1 -8"},
		{"M1 2a3 4 5 0 1 7 8z", "M1 2a3 4 5 0 1 7 8z"},
		{"M1 2a3 4 5 227 8z", "M1 2a3 4 5 227 8z"},
	} {
		if got := normalizePathArcs(tc.before); got != tc.want {
			t.Errorf("normalizePathArcs(%q) = %q, want %q", tc.before, got, tc.want)
		}
	}
}
