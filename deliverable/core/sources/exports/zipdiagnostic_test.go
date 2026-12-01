package exports

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestWholeZIPFailureFixedClassesAndBoundedPrefix(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"login", "<!doctype html><html><form><input type=password value=fictional-secret></form>", "html_login_like"},
		{"html", "<html><head><title>temporarily unavailable</title></head>", "html_like"},
		{"json", " {\"fictional_private_token\":\"example\"}", "json_like"},
		{"guarded-json", "for (;;); {\"error\":true}", "json_like"},
		{"other", strings.Repeat("fictional-private-", 200), "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &deliveryBody{Reader: strings.NewReader(tc.body)}
			client := &http.Client{Transport: deliveryTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, ContentLength: -1, ProtoMajor: 1, TransferEncoding: []string{"chunked"}, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}, Body: body}, nil
			})}
			dir := t.TempDir()
			reader, e := OpenZipDelivery(t.Context(), client, "https://bigzipfiles.instagram.com/fictional?not_logged=private", http.Header{}, dir)
			if reader != nil || !errors.Is(e, ErrNoRanges) || RangeFailureReason(e) != "zip" {
				t.Fatal("bad body accepted")
			}
			stage, prefix, stream, media := ZipFailureClasses(e)
			if stage != "signature" || prefix != tc.want || stream != "http1_chunked" || media != "html" {
				t.Fatalf("fixed categories=%s/%s/%s/%s", stage, prefix, stream, media)
			}
			if body.read > 512 {
				t.Fatal("diagnostic prefix exceeded bound")
			}
			if strings.Contains(e.Error(), "fictional") || strings.Contains(e.Error(), "private") {
				t.Fatal("error leaked fixture data")
			}
		})
	}
}

func TestWholeZIPStructureFailureIsSeparate(t *testing.T) {
	data := deliveryZIP(t)
	data = data[:len(data)/2]
	client := &http.Client{Transport: deliveryTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: -1, ProtoMajor: 2, Header: http.Header{"Content-Type": {"application/zip"}}, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})}
	r, e := OpenZipDelivery(t.Context(), client, "https://bigzipfiles.instagram.com/fixture", http.Header{}, t.TempDir())
	stage, prefix, stream, media := ZipFailureClasses(e)
	if r != nil || RangeFailureReason(e) != "zip" || stage != "structure" || prefix != "zip_signature" || stream != "http2_unknown" || media != "zip" {
		t.Fatal("structure error collapsed into signature")
	}
}

func TestZIPDiagnosticUnknownErrorsAndHeadersNeverEscape(t *testing.T) {
	stage, prefix, stream, media := ZipFailureClasses(errors.New("fictional private content"))
	if stage != "not_checked" || prefix != "not_checked" || stream != "not_checked" || media != "not_checked" {
		t.Fatal("unknown error exposed")
	}
	for _, v := range []string{"https://example.com/fictional?token=secret", "text/html; invalid=\"", "fictional/type"} {
		if zipMediaClass(v) != "other" {
			t.Fatal("unreviewed header exposed")
		}
	}
}
