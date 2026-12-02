package localmx

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"

	"most/core/store"
)

// networkTagType is the room state where a chat's last network tag is kept, so that only a change
// on the network acts on the hub (views.md "Network pins and archives").
const networkTagType = "fi.mau.mux.network_tag"

type networkTag struct {
	Tag event.RoomTag `json:"tag"`
}

// networkTagOf returns the last network tag stored for a room, and whether one was stored.
func (c *Connector) networkTagOf(ctx context.Context, roomID string) (event.RoomTag, bool, error) {
	st, err := c.Store.GetState(ctx, roomID, networkTagType, "")
	if err != nil || st == nil {
		return "", false, err
	}
	var v networkTag
	_ = json.Unmarshal(st.Content, &v)
	return v.Tag, true, nil
}

// applyNetworkTag records a room's network tag (bridgev2's TagRoom: one tag at a time, "" for none)
// and applies a change of it to the thread's pin and archive.
func (c *Connector) applyNetworkTag(ctx context.Context, roomID id.RoomID, tag event.RoomTag, isTagged bool) error {
	if c.isStoryRoom(roomID) {
		return nil
	}
	convID, _, err := c.Store.ConversationIDByNativeID(ctx, string(roomID))
	if err != nil || convID == 0 {
		return err
	}
	prev, known, err := c.networkTagOf(ctx, string(roomID))
	if err != nil {
		return err
	}
	next := prev
	switch {
	case tag == "":
		next = ""
	case isTagged:
		next = tag
	case prev == tag:
		next = ""
	}
	if next != event.RoomTagFavourite && next != event.RoomTagLowPriority {
		next = ""
	}
	if known && next == prev {
		return nil
	}
	raw, _ := json.Marshal(networkTag{Tag: next})
	if err = c.Store.PutState(ctx, &store.StateEvent{RoomID: string(roomID), Type: networkTagType, Sender: OwnerMXID.String(), Content: raw, TS: time.Now().UnixMilli()}); err != nil {
		return err
	}
	if err = c.Store.SetConversationPinned(ctx, convID, next == event.RoomTagFavourite); err != nil {
		return err
	}
	conv, err := c.Store.GetConversation(ctx, convID)
	if err != nil || conv == nil {
		return err
	}
	threadID := store.ThreadIDOf(conv)
	wasPinned, isPinned := prev == event.RoomTagFavourite, next == event.RoomTagFavourite
	wasArchived, isArchived := prev == event.RoomTagLowPriority, next == event.RoomTagLowPriority
	if !known {
		// The first state seen applies like a change, unless the user already chose in mux.
		if isPinned {
			if chosen, err := c.Store.ThreadHasPinRow(ctx, threadID); err != nil || chosen {
				isPinned = false
				wasPinned = false
			}
		}
		if isArchived {
			if chosen, err := c.Store.ThreadHasArchiveRow(ctx, threadID); err != nil || chosen {
				isArchived = false
				wasArchived = false
			}
		}
	}
	switch {
	case isPinned && !wasPinned:
		err = c.Store.PinThread(ctx, threadID)
	case wasPinned && !isPinned:
		var other bool
		if other, err = c.otherTagged(ctx, threadID, string(roomID), event.RoomTagFavourite, false); err == nil && !other {
			err = c.Store.UnpinThread(ctx, threadID)
		}
	}
	if err != nil {
		return err
	}
	switch {
	case isArchived && !wasArchived:
		var all bool
		if all, err = c.otherTagged(ctx, threadID, string(roomID), event.RoomTagLowPriority, true); err == nil && all {
			err = c.Store.ArchiveThread(ctx, threadID)
		}
	case wasArchived && !isArchived:
		err = c.Store.UnarchiveThread(ctx, threadID)
	}
	if err != nil {
		return err
	}
	c.Sink.ConversationChanged(ctx, convID)
	return nil
}

// otherTagged checks the thread's other chat conversations (rooms) for a network tag: with all set,
// whether every one has it; otherwise whether any has it.
func (c *Connector) otherTagged(ctx context.Context, threadID, roomID string, tag event.RoomTag, all bool) (bool, error) {
	convs, err := c.Store.ThreadConversations(ctx, threadID)
	if err != nil {
		return false, err
	}
	for _, conv := range convs {
		if conv.NativeID == roomID || !strings.HasPrefix(conv.NativeID, "!") {
			continue
		}
		t, _, err := c.networkTagOf(ctx, conv.NativeID)
		if err != nil {
			return false, err
		}
		if all && t != tag {
			return false, nil
		}
		if !all && t == tag {
			return true, nil
		}
	}
	return all, nil
}

// snapshotsChatState reports whether the network resends a chat's whole mute and marked-unread
// state on every sync rather than its changes: Signal's storage service (chat-networks.md
// "Signal"). For such a network only a change acts, so a mute or read made in mux stays.
func (c *Connector) snapshotsChatState() bool { return c.Network == "signal" }

// networkFlagChanged records a snapshot flag ("mute" or "unread") for a room and reports whether
// it should be applied: a change of the stored value, or a first value that is set.
func (c *Connector) networkFlagChanged(ctx context.Context, roomID id.RoomID, flag string, value bool) (bool, error) {
	typ := "fi.mau.mux.network_" + flag
	st, err := c.Store.GetState(ctx, string(roomID), typ, "")
	if err != nil {
		return false, err
	}
	var prev struct {
		On bool `json:"on"`
	}
	known := st != nil && json.Unmarshal(st.Content, &prev) == nil
	if known && prev.On == value {
		return false, nil
	}
	raw, _ := json.Marshal(map[string]bool{"on": value})
	if err = c.Store.PutState(ctx, &store.StateEvent{RoomID: string(roomID), Type: typ, Sender: OwnerMXID.String(), Content: raw, TS: time.Now().UnixMilli()}); err != nil {
		return false, err
	}
	return known || value, nil
}
