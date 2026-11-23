package gmail

import (
	"strings"
	"testing"
)

func TestStripGmailQuoteHTML(t *testing.T) {
	html := `<div dir="ltr">Sounds good,<br>see you there.</div><br><div class="gmail_quote"><div class="gmail_attr">On Mon, Nadja wrote:<br></div><blockquote>Coffee at 10?</blockquote></div>`
	text, quoted := Strip("", html)
	if text != "Sounds good,\nsee you there." {
		t.Fatalf("text %q", text)
	}
	if !strings.Contains(quoted, "Coffee at 10?") {
		t.Fatalf("quoted %q", quoted)
	}
}

func TestStripPlainSignature(t *testing.T) {
	text, quoted := Strip("Thanks!\n\n-- \nBob\nACME Inc.", "")
	if text != "Thanks!" || !strings.Contains(quoted, "ACME") {
		t.Fatalf("%q / %q", text, quoted)
	}
}

func TestParseMultipartWithInvite(t *testing.T) {
	raw := "From: Nadja <nadja@example.com>\r\nTo: me@gmail.com\r\nSubject: =?UTF-8?Q?Caf=C3=A9?=\r\nMessage-ID: <x1@example.com>\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n" +
		"--b\r\nContent-Type: text/plain; charset=iso-8859-1\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nCaf=E9 at 10?\r\n" +
		"--b\r\nContent-Type: text/calendar; method=REQUEST\r\n\r\nBEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:ev1@google.com\r\nDTSTART:20261120T100000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n" +
		"--b\r\nContent-Type: application/pdf\r\nContent-Disposition: attachment; filename=menu.pdf\r\n\r\nPDFDATA\r\n--b--\r\n"
	p, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if p.Subject != "Café" || strings.TrimSpace(p.PlainText) != "Café at 10?" || p.MessageID != "x1@example.com" {
		t.Fatalf("%+v", p)
	}
	if len(p.Calendars) != 1 || len(p.Attachments) != 1 || p.Attachments[0].Name != "menu.pdf" {
		t.Fatalf("parts: %d calendars, %+v", len(p.Calendars), p.Attachments)
	}
	if BaseSubject("Re: Fwd: RE: Plans") != "Plans" {
		t.Fatal("BaseSubject")
	}
}

func TestRenderHTMLInlinesCidAndBlocksRemote(t *testing.T) {
	raw := "From: a@example.com\r\nSubject: x\r\nMIME-Version: 1.0\r\nContent-Type: multipart/related; boundary=b\r\n\r\n" +
		"--b\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>Hi <img src=\"cid:logo1\"> <img src=\"https://tracker.example/p.gif\"></p><script>alert(1)</script>\r\n" +
		"--b\r\nContent-Type: image/png\r\nContent-ID: <logo1>\r\nContent-Transfer-Encoding: base64\r\n\r\niVBORw0KGgo=\r\n--b--\r\n"
	out, remote, err := RenderHTML([]byte(raw), false)
	if err != nil {
		t.Fatal(err)
	}
	if !remote || !strings.Contains(out, "data:image/png;base64,iVBORw0KGgo=") || !strings.Contains(out, "img-src data:;") || !strings.Contains(out, "script-src 'none'") {
		t.Fatalf("render: remote=%v\n%s", remote, out)
	}
	if out, _, _ = RenderHTML([]byte(raw), true); !strings.Contains(out, "img-src data: https: http:") {
		t.Fatal("remote images not allowed when asked")
	}
}
