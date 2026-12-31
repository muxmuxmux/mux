//go:build goolm

package matrix

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/bridgev2/simplevent"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// Live locations (location-sharing.md "Matrix"): MSC3489. A share is a beacon_info state event
// whose state key is the sharer, with live, timeout and its start; each position is a beacon
// message event referencing it; the share ends with a new beacon_info with live false. mautrix-go
// has no types for them, so they are defined here, with the unstable names Element uses.

const (
	beaconInfoStable   = "m.beacon_info"
	beaconInfoUnstable = "org.matrix.msc3672.beacon_info"
	beaconStable       = "m.beacon"
	beaconUnstable     = "org.matrix.msc3672.beacon"
)

func isBeaconInfo(t string) bool { return t == beaconInfoStable || t == beaconInfoUnstable }
func isBeacon(t string) bool     { return t == beaconStable || t == beaconUnstable }

type beaconAsset struct {
	Type string `json:"type"`
}

// beaconInfoContent is a beacon_info state event's content.
type beaconInfoContent struct {
	Description string       `json:"description,omitempty"`
	Live        bool         `json:"live"`
	Timeout     int64        `json:"timeout"`
	TSUnstable  int64        `json:"org.matrix.msc3488.ts,omitempty"`
	TSStable    int64        `json:"m.ts,omitempty"`
	Asset       *beaconAsset `json:"org.matrix.msc3488.asset,omitempty"`
}

func (b *beaconInfoContent) start(fallback int64) int64 {
	switch {
	case b.TSStable > 0:
		return b.TSStable
	case b.TSUnstable > 0:
		return b.TSUnstable
	}
	return fallback
}

type locationContent struct {
	URI         string `json:"uri"`
	Description string `json:"description,omitempty"`
}

type beaconRelation struct {
	RelType string `json:"rel_type"`
	EventID string `json:"event_id"`
}

// beaconContent is a beacon message event's content.
type beaconContent struct {
	RelatesTo   *beaconRelation  `json:"m.relates_to,omitempty"`
	LocUnstable *locationContent `json:"org.matrix.msc3488.location,omitempty"`
	LocStable   *locationContent `json:"m.location,omitempty"`
	TSUnstable  int64            `json:"org.matrix.msc3488.ts,omitempty"`
	TSStable    int64            `json:"m.ts,omitempty"`
}

func (b *beaconContent) uri() string {
	if b.LocStable != nil && b.LocStable.URI != "" {
		return b.LocStable.URI
	}
	if b.LocUnstable != nil {
		return b.LocUnstable.URI
	}
	return ""
}

func (b *beaconContent) ts(fallback int64) int64 {
	switch {
	case b.TSStable > 0:
		return b.TSStable
	case b.TSUnstable > 0:
		return b.TSUnstable
	}
	return fallback
}

// parseGeo reads "geo:48.1,17.1;u=35".
func parseGeo(uri string) (lat, lng float64, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(uri), "geo:")
	if !found {
		return 0, 0, false
	}
	if i := strings.IndexAny(rest, ";?"); i >= 0 {
		rest = rest[:i]
	}
	parts := strings.Split(rest, ",")
	if len(parts) < 2 {
		return 0, 0, false
	}
	var err1, err2 error
	lat, err1 = strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	lng, err2 = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	return lat, lng, err1 == nil && err2 == nil && lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180
}

func geoURI(lat, lng float64) string {
	return "geo:" + strconv.FormatFloat(lat, 'f', 6, 64) + "," + strconv.FormatFloat(lng, 'f', 6, 64)
}

// rawContent is an event's content as sent.
func rawContent(evt *event.Event) []byte {
	if len(evt.Content.VeryRaw) > 0 {
		return evt.Content.VeryRaw
	}
	b, _ := json.Marshal(evt.Content.Raw)
	return b
}

// LiveUpdate is a position of a live location whose start message the connector bridged.
type LiveUpdate struct {
	Login     *bridgev2.UserLogin
	MessageID networkid.MessageID
	Lat, Lng  float64
	Updated   time.Time
	Until     time.Time
	Stopped   bool
}

// beacon is one share this client knows of.
type beacon struct {
	key     networkid.PortalKey
	sender  id.UserID
	start   int64
	until   int64
	created bool
	stopped int64
}

type beaconState struct {
	mu sync.Mutex
	// byInfo is each share by its beacon_info event ID; bySender is the share each sender runs
	// in each room, for the stop.
	byInfo   map[id.EventID]*beacon
	bySender map[string]id.EventID
}

func (s *beaconState) get(infoID id.EventID) *beacon {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b := s.byInfo[infoID]; b != nil {
		snapshot := *b
		return &snapshot
	}
	return nil
}

func (s *beaconState) put(infoID id.EventID, b *beacon) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byInfo == nil {
		s.byInfo, s.bySender = map[id.EventID]*beacon{}, map[string]id.EventID{}
	}
	if previous := s.byInfo[infoID]; previous != nil {
		if previous.key != b.key || previous.sender != b.sender || previous.start > 0 {
			return
		}
		b.stopped = previous.stopped
	}
	s.byInfo[infoID] = b
	senderKey := string(b.key.ID) + "|" + string(b.sender)
	if current := s.byInfo[s.bySender[senderKey]]; current == nil || b.start > current.start {
		s.bySender[senderKey] = infoID
	}
}

// runs reports whether the newest known share of a sender is still running.
func (s *beaconState) runs(key networkid.PortalKey, sender id.UserID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.byInfo[s.bySender[string(key.ID)+"|"+string(sender)]]
	return b != nil && b.stopped == 0
}

// stop binds a terminal event to the original share, even if its first point has not arrived.
func (s *beaconState) stop(key networkid.PortalKey, sender id.UserID, infoID id.EventID, start, at int64) id.EventID {
	s.mu.Lock()
	defer s.mu.Unlock()
	if at <= 0 {
		return ""
	}
	if infoID == "" {
		infoID = s.bySender[string(key.ID)+"|"+string(sender)]
		b := s.byInfo[infoID]
		if b == nil || start <= 0 || b.start != start {
			return ""
		}
	}
	if s.byInfo == nil {
		s.byInfo, s.bySender = map[id.EventID]*beacon{}, map[string]id.EventID{}
	}
	b := s.byInfo[infoID]
	if b == nil {
		b = &beacon{key: key, sender: sender}
		s.byInfo[infoID] = b
	}
	if b.key != key || b.sender != sender || b.start > at || b.stopped != 0 {
		return ""
	}
	b.stopped = at
	return infoID
}

func (s *beaconState) point(infoID id.EventID, key networkid.PortalKey, sender id.UserID, ts int64) (beacon, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.byInfo[infoID]
	if b == nil || b.key != key || b.sender != sender || b.start <= 0 || ts < b.start || ts > b.until ||
		(b.stopped != 0 && (ts > b.stopped || b.created)) {
		return beacon{}, false, false
	}
	first := !b.created
	b.created = true
	return *b, first, true
}

// replaced reports whether a later share of the same sender in the same room took a share's place:
// a room keeps one beacon_info per user, so a stop of the earlier share would end the later one.
func (s *beaconState) replaced(infoID id.EventID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.byInfo[infoID]
	if b == nil {
		return false
	}
	for _, o := range s.byInfo {
		if o.key.ID == b.key.ID && o.sender == b.sender && o.start > b.start {
			return true
		}
	}
	return false
}

func (c *MatrixClient) emitLive(u LiveUpdate) {
	if c.mc.OnLive != nil {
		u.Login = c.login
		c.mc.OnLive(u)
	}
}

// handleBeaconInfo notes a share starting, or ends the exact share replaced by a stop.
func (c *MatrixClient) handleBeaconInfo(key networkid.PortalKey, evt *event.Event) {
	var info beaconInfoContent
	if evt.StateKey == nil || *evt.StateKey != string(evt.Sender) || evt.Sender == "" ||
		(evt.RoomID != "" && evt.RoomID != id.RoomID(key.ID)) || json.Unmarshal(rawContent(evt), &info) != nil {
		return
	}
	if info.Live {
		start := info.start(evt.Timestamp)
		if start > 0 && info.Timeout > 0 && start+info.Timeout > start {
			c.beacons.put(evt.ID, &beacon{key: key, sender: evt.Sender, start: start, until: start + info.Timeout})
		}
		return
	}
	infoID := c.beacons.stop(key, evt.Sender, evt.Unsigned.ReplacesState, info.start(0), evt.Timestamp)
	if infoID != "" {
		c.emitLive(LiveUpdate{MessageID: networkid.MessageID(infoID), Updated: time.UnixMilli(evt.Timestamp), Stopped: true})
	}
}

// handleBeacon turns a position into the share's start message the first time, and into a live
// update every time.
func (c *MatrixClient) handleBeacon(ctx context.Context, key networkid.PortalKey, evt *event.Event) {
	var bc beaconContent
	if json.Unmarshal(rawContent(evt), &bc) != nil || bc.RelatesTo == nil ||
		bc.RelatesTo.RelType != "m.reference" || bc.RelatesTo.EventID == "" || evt.Sender == "" ||
		(evt.RoomID != "" && evt.RoomID != id.RoomID(key.ID)) {
		return
	}
	lat, lng, ok := parseGeo(bc.uri())
	if !ok {
		return
	}
	infoID := id.EventID(bc.RelatesTo.EventID)
	ts := bc.ts(evt.Timestamp)
	known := c.beacons.get(infoID)
	if known != nil && (known.key != key || known.sender != evt.Sender || (known.stopped != 0 && ts > known.stopped)) {
		return
	}
	if known == nil || known.start == 0 {
		b, _ := c.readBeacon(ctx, key, infoID)
		if b == nil || b.sender != evt.Sender {
			return
		}
		c.beacons.put(infoID, b)
	}
	b, first, ok := c.beacons.point(infoID, key, evt.Sender, ts)
	if !ok {
		return
	}
	if first {
		location := map[string]any{"until_ts": b.until, "stopped": b.stopped != 0}
		uri := geoURI(lat, lng)
		c.queue(&simplevent.Message[*event.Event]{
			EventMeta: simplevent.EventMeta{Type: bridgev2.RemoteEventMessage, PortalKey: key, Sender: c.sender(b.sender),
				Timestamp: time.UnixMilli(b.start), CreatePortal: true},
			ID: networkid.MessageID(infoID), Data: evt,
			ConvertMessageFunc: func(context.Context, *bridgev2.Portal, bridgev2.MatrixAPI, *event.Event) (*bridgev2.ConvertedMessage, error) {
				return &bridgev2.ConvertedMessage{Parts: []*bridgev2.ConvertedMessagePart{{
					Type:    event.EventMessage,
					Content: &event.MessageEventContent{MsgType: event.MsgLocation, Body: "Live location", GeoURI: uri},
					Extra:   map[string]any{"io.most.live": location},
				}}}, nil
			},
		})
	}
	if b.stopped == 0 {
		c.emitLive(LiveUpdate{MessageID: networkid.MessageID(infoID), Lat: lat, Lng: lng, Updated: time.UnixMilli(ts), Until: time.UnixMilli(b.until)})
	}
}

// readBeacon reads the beacon_info of a share that started before this session; nil when the event
// starts none.
func (c *MatrixClient) readBeacon(ctx context.Context, key networkid.PortalKey, infoID id.EventID) (*beacon, error) {
	info, err := c.cli.GetEvent(ctx, id.RoomID(key.ID), infoID)
	if err != nil || info == nil || info.ID != infoID || !isBeaconInfo(info.Type.Type) {
		return nil, err
	}
	var content beaconInfoContent
	if json.Unmarshal(rawContent(info), &content) != nil || !content.Live {
		return nil, nil
	}
	start := content.start(info.Timestamp)
	if info.StateKey == nil || *info.StateKey != string(info.Sender) || info.Sender == "" ||
		(info.RoomID != "" && info.RoomID != id.RoomID(key.ID)) ||
		start <= 0 || content.Timeout <= 0 || start+content.Timeout <= start {
		return nil, nil
	}
	return &beacon{key: key, sender: info.Sender, start: start, until: start + content.Timeout}, nil
}

// StartLive starts the user's live location in a room: a beacon_info for them, then the first
// beacon. It is called only for a share the user started.
func (c *MatrixClient) StartLive(ctx context.Context, portal networkid.PortalKey, lat, lng float64, d time.Duration) (networkid.MessageID, error) {
	roomID := id.RoomID(portal.ID)
	encrypted, err := c.prepareSend(ctx, roomID)
	if err != nil {
		return "", err
	}
	now := time.Now().UnixMilli()
	info := &beaconInfoContent{Live: true, Timeout: d.Milliseconds(), TSUnstable: now, Asset: &beaconAsset{Type: "m.self"}}
	resp, err := c.cli.SendStateEvent(ctx, roomID, event.Type{Type: beaconInfoUnstable, Class: event.StateEventType}, string(c.ownID()), info)
	if err != nil {
		return "", sendError(ctx, err)
	}
	c.beacons.put(resp.EventID, &beacon{key: portal, sender: c.ownID(), start: now, until: now + info.Timeout})
	if err = c.sendBeacon(ctx, roomID, resp.EventID, lat, lng, encrypted); err != nil {
		return "", err
	}
	return networkid.MessageID(resp.EventID), nil
}

func (c *MatrixClient) sendBeacon(ctx context.Context, roomID id.RoomID, infoID id.EventID, lat, lng float64, encrypted bool) error {
	content := &beaconContent{
		RelatesTo:   &beaconRelation{RelType: "m.reference", EventID: string(infoID)},
		LocUnstable: &locationContent{URI: geoURI(lat, lng)},
		TSUnstable:  time.Now().UnixMilli(),
	}
	_, err := c.sendRoomEvent(ctx, roomID, event.Type{Type: beaconUnstable, Class: event.MessageEventType}, content, encrypted)
	return sendError(ctx, err)
}

// UpdateLive sends a new position of the user's share.
func (c *MatrixClient) UpdateLive(ctx context.Context, portal networkid.PortalKey, msg networkid.MessageID, lat, lng float64) error {
	roomID := id.RoomID(portal.ID)
	encrypted, err := c.prepareSend(ctx, roomID)
	if err != nil {
		return err
	}
	return c.sendBeacon(ctx, roomID, id.EventID(msg), lat, lng, encrypted)
}

// StopLive ends the user's share: a beacon_info with live false. A share left by a previous run is
// read from the room first; one that ran out, or that a newer share replaced, needs no stop.
func (c *MatrixClient) StopLive(ctx context.Context, portal networkid.PortalKey, msg networkid.MessageID) error {
	if c.beacons.replaced(id.EventID(msg)) {
		return nil // already ended by the share that took its place
	}
	b := c.beacons.get(id.EventID(msg))
	if b != nil && b.stopped != 0 {
		return nil
	}
	if b == nil {
		if c.beacons.runs(portal, c.ownID()) {
			return nil
		}
		var err error
		if b, err = c.readBeacon(ctx, portal, id.EventID(msg)); err != nil {
			return sendError(ctx, err)
		}
		if b == nil || b.sender != c.ownID() {
			return errors.New("this live location is not running here")
		}
		if b.until <= time.Now().UnixMilli() {
			return nil
		}
	}
	info := &beaconInfoContent{Live: false, Timeout: b.until - b.start, TSUnstable: b.start, Asset: &beaconAsset{Type: "m.self"}}
	_, err := c.cli.SendStateEvent(ctx, id.RoomID(portal.ID), event.Type{Type: beaconInfoUnstable, Class: event.StateEventType}, string(c.ownID()), info)
	return sendError(ctx, err)
}
