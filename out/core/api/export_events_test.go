package api

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

func TestExportEventsLogOnlyWhitelistedEnumFields(t *testing.T) {
	var out bytes.Buffer
	c := &Core{log: zerolog.New(&out)}
	c.logExportEvent(exportEvent{Network: "messenger", Event: "browser_destination_rejected", Fields: map[string]string{
		"class": "HttpsOrigin", "origin": "MetaFbsbx", "gesture": "true",
		"url": "https://example.com/private", "title_marker": "has a space", "status": "200",
	}})
	line := out.String()
	for _, want := range []string{`"stage":"android_browser_destination_rejected"`, `"class":"HttpsOrigin"`, `"origin":"MetaFbsbx"`, `"status":"200"`} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %s in %s", want, line)
		}
	}
	for _, leak := range []string{"example.com", "has a space", `"url"`} {
		if strings.Contains(line, leak) {
			t.Errorf("leaked %s in %s", leak, line)
		}
	}
	out.Reset()
	c.logExportEvent(exportEvent{Network: "email", Event: "transfer_body"})
	c.logExportEvent(exportEvent{Network: "instagram", Event: "free text event"})
	if out.Len() != 0 {
		t.Fatalf("unlisted network or event logged: %s", out.String())
	}
}

func TestProviderPageDetectionLogsFixedFields(t *testing.T) {
	var out bytes.Buffer
	c := &Core{log: zerolog.New(&out)}
	c.logExportEvent(exportEvent{Network: "messenger", Event: "provider_page_detection", Fields: map[string]string{
		"page": "2", "detector": "List", "current": "selected", "create": "1", "issue": "none",
		"url": "https://example.com/private", "account": "ExampleName", "page_text": "ExampleWords",
		"result": "ExampleToken", "scope": "ExampleScope", "cards": "ExampleCount", "pulse": "present",
	}})
	line := out.String()
	for _, want := range []string{`"stage":"android_provider_page_detection"`, `"detector":"List"`, `"current":"selected"`, `"create":"1"`} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %s in %s", want, line)
		}
	}
	if strings.Contains(line, "Example") || strings.Contains(line, "example.com") {
		t.Fatalf("page data leaked: %s", line)
	}
}

func TestProviderFilePageDetectionLogsOnlyShape(t *testing.T) {
	var out bytes.Buffer
	c := &Core{log: zerolog.New(&out)}
	c.logExportEvent(exportEvent{Network: "messenger", Event: "provider_page_detection", Fields: map[string]string{
		"detector": "Files", "result": "Incomplete", "controls": "2", "disabled": "1",
		"url": "https://example.com/private.zip", "file": "ExampleFile", "account": "ExampleAccount",
	}})
	line := out.String()
	for _, want := range []string{`"detector":"Files"`, `"result":"Incomplete"`, `"controls":"2"`, `"disabled":"1"`} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %s in %s", want, line)
		}
	}
	if strings.Contains(line, "Example") || strings.Contains(line, "example.com") {
		t.Fatalf("file data leaked: %s", line)
	}
}

func TestProviderReceiptDiagnosticsKeepFixedSaveReason(t *testing.T) {
	var out bytes.Buffer
	c := &Core{log: zerolog.New(&out)}
	c.logExportEvent(exportEvent{Network: "messenger", Event: "provider_page_detection", Fields: map[string]string{
		"detector": "Receipt", "result": "SaveFailed", "issue": "receipt_core",
		"account": "ExampleAccount", "page_text": "ExampleText",
	}})
	line := out.String()
	for _, want := range []string{`"detector":"Receipt"`, `"result":"SaveFailed"`, `"issue":"receipt_core"`} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %s in %s", want, line)
		}
	}
	if strings.Contains(line, "Example") {
		t.Fatalf("provider data leaked: %s", line)
	}
}
