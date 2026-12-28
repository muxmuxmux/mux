package gmail

import (
	"strings"
	"testing"

	"most/core/sources/gmail/gmailtest"
)

func TestGoogleDocsNotificationsKeepEnvelopeAndExactReplyRoutes(t *testing.T) {
	h := newHarness(t, "")
	const firstRelay = "d+fixture-a@docs.google.com"
	const secondRelay = "d+fixture-b@docs.google.com"
	const comments = "comments-noreply@docs.google.com"
	const drive = "drive-shares-dm-noreply@google.com"
	const direct = "d+fixture-a@example.com"
	for _, fixture := range []struct {
		thread uint64
		from   string
		id     string
	}{
		{9, `"Alice Stone (Google Docs)" <` + firstRelay + `>`, "doc-first@example.com"},
		{10, `"Bob Stone (Google Docs)" <` + secondRelay + `>`, "doc-second@example.com"},
		{11, `"Alice Stone (Google Docs)" <` + comments + `>`, "doc-comments@example.com"},
		{12, `"Bob Stone (Google Docs)" <` + drive + `>`, "doc-share@example.com"},
		{13, `"Alice Stone (Google Docs)" <` + direct + `>`, "personal@example.com"},
	} {
		mail := mkMail(fixture.from, me, "", "Fixture", fixture.id, "", "Sample email")
		mail = []byte("Reply-To: <" + firstRelay + ">, <" + secondRelay + ">\r\n" + string(mail))
		h.f.Add(&gmailtest.Msg{ThrID: fixture.thread, Labels: []string{`\Inbox`}, Raw: mail})
	}
	h.run()
	h.waitSync()
	for index, want := range []string{firstRelay, secondRelay, comments, drive, direct} {
		items := h.items(h.conv(uint64(index + 9)).ID)
		if len(items) != 1 || (items[0].SenderIdentityID != nil) != (want == direct) {
			t.Fatalf("mail %d incorrectly projected a sender identity", index)
		}
		p, err := DecodePayload(items[0].Payload)
		if err != nil || p.From.Addr != want || !strings.HasSuffix(p.From.Name, " (Google Docs)") || len(p.ReplyTo) != 2 {
			t.Fatalf("mail %d lost envelope data: %v", index, err)
		}
		to, _ := h.acc.replyRecipients(p, false)
		if len(to) != 2 || to[0].Addr != firstRelay || to[1].Addr != secondRelay {
			t.Fatal("reply routing collapsed distinct Docs relay tokens")
		}
	}
}
