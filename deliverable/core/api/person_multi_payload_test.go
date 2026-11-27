package api

import (
	"os"
	"path/filepath"
	"testing"

	"most/core/store"
)

func TestPersonMultiAttachmentChecksEveryRouteAndCopiesBytes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "fixture.pdf")
	data := []byte("%PDF-1.7\nfixture")
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	attachment, frozen, err := personMultiReadAttachment(&mediaParams{
		Path: file, Kind: "file", Mime: "application/pdf", Name: "fixture.pdf",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if string(frozen) != string(data) || attachment.Size != int64(len(data)) {
		t.Fatal("attachment was not captured independently of the draft path")
	}
	if err := personMultiCheckAttachment(personMultiEmailMedia(), attachment, "Shared body"); err != nil {
		t.Fatal(err)
	}
	chat := &MediaFeatures{Kinds: map[string]*MediaKind{"file": {MimeTypes: map[string]int{"application/pdf": 2}, MaxSize: 8, Caption: true}}}
	if err := personMultiCheckAttachment(chat, attachment, "Shared body"); err == nil {
		t.Fatal("accepted beyond a route's size limit")
	}
	chat.Kinds["file"].MaxSize = 999
	chat.Kinds["file"].Caption = false
	if err := personMultiCheckAttachment(chat, attachment, "Shared body"); err == nil {
		t.Fatal("accepted shared text through a route without captions")
	}
	if err := personMultiCheckAttachment(chat, attachment, ""); err != nil {
		t.Fatal(err)
	}
	if err := personMultiCheckAttachment(chat, &store.PersonMultiSendAttachment{
		Kind: "file", Mime: "application/zip", Size: 5,
	}, ""); err == nil {
		t.Fatal("accepted an unadvertised MIME type")
	}
}
