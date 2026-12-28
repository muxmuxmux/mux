package localmx

import (
	"context"
	"testing"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
)

func TestLocationSummary(t *testing.T) {
	cases := map[string]string{
		`{"msgtype":"m.location","body":"Hlavné námestie 1, Bratislava","geo_uri":"geo:48.14,17.10"}`:                                                           "Location: Hlavné námestie 1, Bratislava",
		`{"msgtype":"m.location","body":"Location","geo_uri":"geo:48.14,17.10"}`:                                                                                "Location",
		`{"msgtype":"m.location","body":"geo:48.14,17.10","geo_uri":"geo:48.14,17.10"}`:                                                                         "Location",
		`{"msgtype":"m.location","body":"Live location: 48.14000, 17.10000\n\nLive updates are only visible in the WhatsApp app.","geo_uri":"geo:48.14,17.10"}`: "Live location",
	}
	for payload, want := range cases {
		if m, ok := MapEvent("m.room.message", []byte(payload), ""); !ok || m.Summary != want {
			t.Errorf("%s: summary %q, want %q", payload, m.Summary, want)
		}
	}
}

func TestWhatsAppLiveBroadcastDoesNotBecomeADirectMessage(t *testing.T) {
	c, sink := newTestConnector(t)
	ctx := context.Background()
	const sender = "16135550101"
	const chat = sender + "@s.whatsapp.net"
	room := RoomIDFor("whatsapp", networkid.PortalKey{ID: chat, Receiver: "16135550100"})
	intent := c.GhostIntent(sender)
	live := &event.MessageEventContent{MsgType: event.MsgLocation, GeoURI: "geo:48.1,17.1",
		Body: "Live location: 48.1, 17.1\n\nLive updates are only visible in the WhatsApp app."}
	static := &event.MessageEventContent{MsgType: event.MsgLocation, GeoURI: live.GeoURI, Body: "Location: Park"}
	notice := &event.MessageEventContent{MsgType: event.MsgNotice, Body: "Started sharing live location\n\nUse the WhatsApp app to see the location."}
	for _, tc := range []struct {
		chat    string
		msgID   string
		content *event.MessageEventContent
		stored  bool
	}{
		{"location@broadcast", "fixture-point", live, false},
		{"location@broadcast", "fixture-point-missing", notice, false},
		{"friends@broadcast", "fixture-static", static, true},
		{chat, "fixture-dm-start", live, true},
		{"12345@g.us", "fixture-group-start", live, true},
	} {
		meta := &bridgev2.MatrixSendExtra{MessageMeta: &database.Message{ID: networkid.MessageID(tc.chat + ":" + chat + ":" + tc.msgID)}}
		resp, err := intent.SendMessage(ctx, room, event.EventMessage, &event.Content{Parsed: tc.content}, meta)
		if err != nil || resp == nil || resp.EventID == "" {
			t.Fatalf("send %s: %+v, %v", tc.msgID, resp, err)
		}
		stored, err := c.Store.ItemByNativeID(ctx, resp.EventID.String())
		if err != nil || (stored != nil) != tc.stored {
			t.Fatalf("%s stored = %t, want %t (%v)", tc.msgID, stored != nil, tc.stored, err)
		}
	}
	if len(sink.added) != 3 {
		t.Fatalf("broadcast point created a message event: %d events", len(sink.added))
	}
}
