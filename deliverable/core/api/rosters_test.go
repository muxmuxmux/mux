package api

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/types"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

// WhatsApp's group list becomes a complete roster read: members by phone number when WhatsApp gives
// it, by privacy ID otherwise, the user left out, and a group's chat linked.
func TestWhatsAppRosterRead(t *testing.T) {
	pn := func(u string) types.JID { return types.NewJID(u, types.DefaultUserServer) }
	lid := func(u string) types.JID { return types.NewJID(u, types.HiddenUserServer) }
	groups := []*types.GroupInfo{{
		JID:       types.NewJID("120363000000000001", types.GroupServer),
		GroupName: types.GroupName{Name: "Climbing"},
		Participants: []types.GroupParticipant{
			{JID: pn("421905000100")}, // the user
			{JID: lid("111"), LID: lid("111"), PhoneNumber: pn("421905000101")}, // a privacy ID with its number
			{JID: lid("222"), LID: lid("222")},                                  // a privacy ID alone
		},
	}}
	ids := map[networkid.UserID]int64{}
	read, err := whatsappRosterRead("whatsapp:1", 5, groups, []string{"421905000100", "999"},
		func(types.JID) int64 { return 7 },
		func(u networkid.UserID, _ types.GroupParticipant) (int64, error) {
			ids[u] = int64(len(ids) + 1)
			return ids[u], nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Groups) != 1 || !read.Full || read.Now != 5 {
		t.Fatalf("read %+v", read)
	}
	g := read.Groups[0]
	if g.Title != "Climbing" || g.Size != 3 || !g.Complete || g.ConversationID != 7 || len(g.Members) != 2 {
		t.Fatalf("group %+v", g)
	}
	if _, ok := ids["421905000101"]; !ok {
		t.Fatalf("member not by phone number: %v", ids)
	}
	if _, ok := ids["lid-222"]; !ok {
		t.Fatalf("privacy-ID member missing: %v", ids)
	}
}

// Numbers are asked in batches of 20, never the user's own, and not again within 30 days.
func TestNumbersToAsk(t *testing.T) {
	now := time.Now()
	var phones []string
	for i := 0; i < 45; i++ {
		phones = append(phones, fmt.Sprintf("+1613555%04d", i))
	}
	phones = append(phones, "0905 000 000")
	asked := map[string]int64{"+16135550000": now.Add(-24 * time.Hour).UnixMilli(), "+16135550001": now.Add(-31 * 24 * time.Hour).UnixMilli()}
	batch, more := numbersToAsk(phones, asked, "+16135550002", now)
	if len(batch) != 20 || !more || batch[0] != "+16135550001" || slices.Contains(batch, "+16135550002") {
		t.Fatalf("batch %v more %v", batch, more)
	}
	batch, more = numbersToAsk(phones[40:], asked, "", now)
	if len(batch) != 5 || more {
		t.Fatalf("last batch %v more %v", batch, more)
	}
}
