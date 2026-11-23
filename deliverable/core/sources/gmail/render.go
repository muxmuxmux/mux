package gmail

import (
	"encoding/base64"
	"html"
	"regexp"
	"strings"
)

var cidRef = regexp.MustCompile(`(?i)cid:([^"'\s)>]+)`)

// RenderHTML prepares a message's full HTML for the sandboxed view (email.md, Rendering): cid: images
// become data: URIs from the MIME itself, and a Content-Security-Policy forbids scripts, frames and,
// unless allowRemote, every remote load. A message without HTML shows its plain text. remote reports
// whether the HTML references remote images.
func RenderHTML(raw []byte, allowRemote bool) (out string, remote bool, err error) {
	p, err := Parse(raw)
	if err != nil {
		return "", false, err
	}
	body := p.HTML
	if body == "" {
		body = "<pre style=\"white-space:pre-wrap;font-family:sans-serif\">" + html.EscapeString(p.PlainText) + "</pre>"
	}
	body = cidRef.ReplaceAllStringFunc(body, func(m string) string {
		id := m[len("cid:"):]
		if part, ok := p.Inline[id]; ok {
			return "data:" + part.Type + ";base64," + base64.StdEncoding.EncodeToString(part.Data)
		}
		return m
	})
	img := "data:"
	if allowRemote {
		img = "data: https: http:"
	}
	csp := "default-src 'none'; img-src " + img + "; style-src 'unsafe-inline'; font-src data:; script-src 'none'; frame-src 'none'; form-action 'none'"
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><meta charset="utf-8">`)
	b.WriteString(`<meta http-equiv="Content-Security-Policy" content="` + csp + `">`)
	b.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1">`)
	b.WriteString(`<style>body{margin:8px;word-wrap:break-word}img{max-width:100%;height:auto}</style></head><body>`)
	b.WriteString(body)
	b.WriteString(`</body></html>`)
	return b.String(), p.RemoteImages, nil
}
