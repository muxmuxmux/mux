package api

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"most/core/sources/devicecalendar"
	"most/core/store"
)

func TestAnalyzerCalendarLiveIntakeAndExactReviewEvidence(t *testing.T) {
	base := time.Date(2026, time.November, 9, 9, 0, 0, 0, time.UTC)
	var ms atomic.Int64
	ms.Store(base.UnixMilli())
	c, _ := newBareCoreWith(t, func() time.Time { return time.UnixMilli(ms.Load()) }, time.UTC)
	ctx, profile := c.ctx, store.GlobalProfile
	calendar := devicecalendar.Calendar{
		ID: "1", AccountName: "me@example.com", AccountType: "fixture", Owner: "me@example.com",
		Name: "Fixture calendar", Access: 700, Visible: true,
	}
	other := calendar
	other.ID, other.Name = "2", "Newly visible calendar"
	newEvent := func(id string, offset time.Duration, title string) devicecalendar.Instance {
		start := base.Add(offset)
		return devicecalendar.Instance{EventID: id, CalendarID: calendar.ID, Title: title, Organizer: "alice@example.com",
			Begin: start.UnixMilli(), End: start.Add(15 * time.Minute).UnixMilli()}
	}
	existing := newEvent("1", 2*time.Hour, "Fixture meeting")
	snapshot := devicecalendar.Request{
		Network: devicecalendar.NetworkAndroid, Zone: "UTC",
		WindowStart: base.Add(-time.Hour).UnixMilli(), WindowEnd: base.Add(8 * time.Hour).UnixMilli(),
		Calendars: []devicecalendar.Calendar{calendar}, Instances: []devicecalendar.Instance{existing},
	}
	queue := func() store.AnalyzerQueueState {
		t.Helper()
		q, err := c.Store.AnalyzerQueue(ctx, profile)
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	call(t, c, "calendar.device_sync", snapshot)
	if q := queue(); len(q.Refs) != 0 {
		t.Fatalf("first calendar snapshot enqueued existing events: %+v", q)
	}

	var history calendarHistoryWindow
	if err := json.Unmarshal(call(t, c, "calendar.history_next", map[string]string{
		"network": devicecalendar.NetworkAndroid,
	}), &history); err != nil || history.WindowEnd <= history.WindowStart {
		t.Fatalf("calendar history window: %+v, %v", history, err)
	}
	historical := newEvent("2", -24*time.Hour, "Imported historical event")
	call(t, c, "calendar.device_history", devicecalendar.Request{
		Network: snapshot.Network, Zone: snapshot.Zone, Calendars: snapshot.Calendars,
		WindowStart: history.WindowStart, WindowEnd: history.WindowEnd, Instances: []devicecalendar.Instance{historical},
	})
	if cursor, err := c.calendarHistoryCursor(snapshot.Network); err != nil || cursor.Events != 1 || cursor.Reached != history.WindowStart {
		t.Fatalf("historical fixture did not run: %+v, %v", cursor, err)
	}
	if q := queue(); len(q.Refs) != 0 {
		t.Fatalf("calendar history entered live Analyzer queue: %+v", q)
	}

	existing.Description = "Bring the updated checklist."
	existing.End += (20 * time.Minute).Milliseconds()
	incoming := newEvent("3", 3*time.Hour, "New incoming booking")
	expanded := newEvent("4", 10*time.Hour, "Outside prior window")
	newCalendar := newEvent("5", 4*time.Hour, "Newly visible historical snapshot")
	newCalendar.CalendarID = other.ID
	ended := newEvent("6", -45*time.Minute, "Already ended on first observation")
	outgoing := newEvent("7", 5*time.Hour, "Created by me")
	outgoing.Organizer = calendar.Owner
	snapshot.WindowEnd = base.Add(12 * time.Hour).UnixMilli()
	snapshot.Calendars = append(snapshot.Calendars, other)
	snapshot.Instances = []devicecalendar.Instance{existing, incoming, expanded, newCalendar, ended, outgoing}
	snapshot.Attendees = map[string][]devicecalendar.Attendee{"1": {{Email: "private-attendee@example.com"}}}
	call(t, c, "calendar.device_sync", snapshot)
	calendarAccount := devicecalendar.AccountID(snapshot.Network, calendar.AccountType, calendar.AccountName)
	itemID := func(event devicecalendar.Instance) int64 {
		t.Helper()
		id, err := c.Store.CalendarOccurrenceItemID(ctx, calendarAccount, event.CalendarID, event.EventID, event.Begin)
		if err != nil || id == 0 {
			t.Fatalf("fixture occurrence %s did not reach the calendar store: %d, %v", event.EventID, id, err)
		}
		return id
	}
	changedID, incomingID := itemID(existing), itemID(incoming)
	if q := queue(); len(q.Refs) != 2 || q.Refs[0].ItemID != changedID || q.Refs[1].ItemID != incomingID {
		t.Fatalf("calendar queue contains more than the live change and addition: %+v", q)
	}

	ms.Store(base.Add(2 * time.Second).UnixMilli())
	const messageAccount = "telegram:fixture-calendar"
	if err := c.Store.UpsertAccount(ctx, &store.Account{ID: messageAccount, Kind: "chat", Network: "telegram"}); err != nil {
		t.Fatal(err)
	}
	chat, _, err := c.Store.EnsureConversation(ctx, "fixture-chat", messageAccount, "dm")
	if err != nil {
		t.Fatal(err)
	}
	message := &store.Item{AccountID: messageAccount, ConversationID: chat, NativeID: "fixture-message",
		Kind: "message", TS: ms.Load(), Summary: "Bring a copy of the agenda."}
	if _, err := c.Store.InsertItem(ctx, message, false); err != nil {
		t.Fatal(err)
	}
	(*sink)(c).ItemAdded(ctx, message, true)

	ms.Store(base.Add(4 * time.Second).UnixMilli())
	call(t, c, "calendar.device_sync", snapshot)
	if q := queue(); len(q.Refs) != 3 || q.Refs[2].ItemID != message.ID || q.NextWindowTS != base.Add(5*time.Second).UnixMilli() {
		t.Fatalf("calendar replay disturbed the mixed batch: %+v", q)
	}
	calls := 0
	engine := analyzerFake(func(_ context.Context, input []analyzerCandidate) ([]analyzerProposal, error) {
		calls++
		if len(input) != 3 || input[0].Ref != changedID || input[1].Ref != incomingID || input[2].Ref != message.ID ||
			input[0].Kind != "event" || input[1].Kind != "event" || input[2].Kind == "event" {
			t.Fatalf("unexpected mixed Analyzer input: %+v", input)
		}
		var event struct {
			Ends    string `json:"ends"`
			Details string `json:"details"`
		}
		if err := json.Unmarshal([]byte(input[0].Excerpt), &event); err != nil ||
			event.Ends != time.UnixMilli(existing.End).UTC().Format(time.RFC3339) ||
			event.Details != existing.Description || strings.Contains(input[0].Excerpt, "private-attendee@example.com") {
			t.Fatalf("Analyzer saw the wrong event revision: %+v, %v", event, err)
		}
		return []analyzerProposal{
			{Ref: changedID, Decision: "review", Title: "Review the updated booking"},
			{Ref: incomingID, Decision: "noop"},
			{Ref: message.ID, Decision: "noop"},
		}, nil
	})
	if err := c.runAnalyzerOpportunity(ctx, profile, engine); err != nil || calls != 0 {
		t.Fatalf("batch started before its fast deadline: calls=%d, %v", calls, err)
	}
	ms.Store(base.Add(5 * time.Second).UnixMilli())
	if err := c.runAnalyzerOpportunity(ctx, profile, engine); err != nil || calls != 1 {
		t.Fatalf("mixed batch did not run once: calls=%d, %v", calls, err)
	}

	var reviews []analyzerReviewView
	if err := json.Unmarshal(call(t, c, "analyzer.reviews", nil), &reviews); err != nil ||
		len(reviews) != 1 || reviews[0].ItemID != changedID || reviews[0].Evidence.Link == "" {
		t.Fatalf("exact event activity review missing: %+v, %v", reviews, err)
	}
	var destination muxAILinkDestination
	if err := json.Unmarshal(call(t, c, "muxai.resolve_link", map[string]string{
		"link": reviews[0].Evidence.Link, "profile_id": profile,
	}), &destination); err != nil || destination.Item == nil || destination.Item.ID != changedID ||
		destination.Item.Kind != "event" || destination.Item.TS != existing.Begin ||
		destination.ConversationID != reviews[0].Evidence.ConversationID {
		t.Fatalf("review opened the wrong occurrence: %+v, %v", destination, err)
	}
	ms.Store(base.Add(3 * time.Minute).UnixMilli())
	call(t, c, "calendar.device_sync", snapshot)
	if q := queue(); len(q.Refs) != 0 {
		t.Fatalf("identical calendar replay requeued completed evidence: %+v", q)
	}
}
