//go:build goolm

package matrix

import (
	"context"
	"testing"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"
)

func TestMatrixChannelThreadRelationUsesRemoteRootAndKeepsQuotesSeparate(t *testing.T) {
	ctx := context.Background()
	c := &MatrixClient{}
	room := networkid.PortalKey{ID: "!fixture:example.com", Receiver: "owner"}
	local := (&event.RelatesTo{}).SetThread("$local-root:most.local", "$local-root:most.local")
	msg := &bridgev2.MatrixMessage{
		MatrixEventBase: bridgev2.MatrixEventBase[*event.MessageEventContent]{
			Portal:  &bridgev2.Portal{Portal: &database.Portal{PortalKey: room}},
			Content: &event.MessageEventContent{MsgType: event.MsgText, Body: "Fixture", RelatesTo: local},
		},
		ThreadRoot: &database.Message{ID: "$remote-root", Room: room},
	}
	rel, err := c.outgoingMessageRelation(ctx, msg)
	if err != nil || rel.GetThreadParent() != "$remote-root" || rel.GetReplyTo() != "$remote-root" ||
		rel.GetNonFallbackReplyTo() != "" || !rel.IsFallingBack {
		t.Fatalf("wire thread relation = %+v, %v", rel, err)
	}
	msg.ReplyTo = &database.Message{ID: "$actual-quote", Room: room}
	rel, err = c.outgoingMessageRelation(ctx, msg)
	if err != nil || rel.GetThreadParent() != "$remote-root" || rel.GetNonFallbackReplyTo() != "$actual-quote" {
		t.Fatalf("wire thread plus explicit quote = %+v, %v", rel, err)
	}
	msg.ThreadRoot.Room = networkid.PortalKey{ID: "!another-room:example.com"}
	if _, err := c.outgoingMessageRelation(ctx, msg); err == nil {
		t.Fatal("an unrelated room became a thread target")
	}
	msg.ThreadRoot = nil
	if _, err := c.outgoingMessageRelation(ctx, msg); err == nil {
		t.Fatal("an unresolved thread request degraded into a channel message")
	}
	msg.Content.RelatesTo = (&event.RelatesTo{}).SetReplyTo("$local-quote")
	rel, err = c.outgoingMessageRelation(ctx, msg)
	if err != nil || rel.GetNonFallbackReplyTo() != "$actual-quote" || rel.GetThreadParent() != "" {
		t.Fatalf("ordinary quote = %+v, %v", rel, err)
	}
}
