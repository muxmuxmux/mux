package localmx

import (
	"time"

	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// Builders for the events the user's actions hand to Bridge.QueueMatrixEvent (chat-networks.md
// "Message features"). Every event names the owner as its sender: bridgev2 resolves the acting user
// from it, and an event without one reaches portal code that dereferences a nil user.

func ownerEvent(roomID id.RoomID, evtType event.Type, parsed any) *event.Event {
	return &event.Event{
		ID: RandomEventID(), RoomID: roomID, Sender: OwnerMXID, Type: evtType,
		Timestamp: time.Now().UnixMilli(), Content: event.Content{Parsed: parsed},
	}
}

// ephemeral marks an event the way bridgev2 routes receipts and typing. It keeps the owner as
// sender, so even a path that ignores the flag has a user to act for.
func ephemeral(evt *event.Event) *event.Event {
	evt.ID = ""
	evt.Type.Class = event.EphemeralEventType
	evt.Mautrix.EventSource = event.SourceEphemeral
	return evt
}

// TextEvent is a text message, optionally a reply to replyTo.
func TextEvent(roomID id.RoomID, text string, replyTo id.EventID) *event.Event {
	content := &event.MessageEventContent{MsgType: event.MsgText, Body: text}
	if replyTo != "" {
		content.RelatesTo = (&event.RelatesTo{}).SetReplyTo(replyTo)
	}
	return ownerEvent(roomID, event.EventMessage, content)
}

// ReactionEvent reacts to target with key (an emoji).
func ReactionEvent(roomID id.RoomID, target id.EventID, key string) *event.Event {
	content := &event.ReactionEventContent{RelatesTo: event.RelatesTo{Type: event.RelAnnotation, EventID: target, Key: key}}
	return ownerEvent(roomID, event.EventReaction, content)
}

// EditEvent replaces the text of the user's message target.
func EditEvent(roomID id.RoomID, target id.EventID, text string) *event.Event {
	newContent := &event.MessageEventContent{MsgType: event.MsgText, Body: text}
	content := &event.MessageEventContent{MsgType: event.MsgText, Body: "* " + text, NewContent: newContent}
	content.RelatesTo = (&event.RelatesTo{}).SetReplace(target)
	return ownerEvent(roomID, event.EventMessage, content)
}

// RedactionEvent deletes target for everyone: a message, or the user's own reaction.
func RedactionEvent(roomID id.RoomID, target id.EventID) *event.Event {
	evt := ownerEvent(roomID, event.EventRedaction, &event.RedactionEventContent{Redacts: target})
	evt.Redacts = target
	return evt
}

// ReadReceiptEvent says the owner read the room up to eventID.
func ReadReceiptEvent(roomID id.RoomID, eventID id.EventID) *event.Event {
	receipt := event.ReceiptEventContent{}
	receipt.Set(eventID, event.ReceiptTypeRead, OwnerMXID, event.ReadReceipt{Timestamp: time.Now()})
	return ephemeral(ownerEvent(roomID, event.EphemeralEventReceipt, &receipt))
}

// TypingEvent says the owner started or stopped typing in the room.
func TypingEvent(roomID id.RoomID, typing bool) *event.Event {
	content := &event.TypingEventContent{UserIDs: []id.UserID{}}
	if typing {
		content.UserIDs = []id.UserID{OwnerMXID}
	}
	return ephemeral(ownerEvent(roomID, event.EphemeralEventTyping, content))
}
