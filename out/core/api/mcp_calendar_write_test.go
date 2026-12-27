package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	tb "most/core/toolbroker"
)

// An answer the host delivered before the wait stopped is the write's result, whichever of the two
// the wait notices first. The host answers and the call is cancelled inside the same publish, so
// both are ready when the wait looks.
func TestMCPCalendarWriteKeepsAnAnswerDeliveredAsTheWaitStops(t *testing.T) {
	f := newMCPFixture(t)
	for i := range 64 {
		ctx, cancel := context.WithCancel(context.Background())
		id := "op-answered-" + itoa(i)
		fn := func(b []byte) {
			var e struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(b, &e) != nil || e.Type != "mcp.calendar.write" {
				return
			}
			if !f.c.mcpCalendarWriteDone(calendarWriteDone{OperationID: id, OK: true, EventID: "42"}) {
				t.Error("the host's answer was not accepted")
			}
			cancel()
		}
		f.c.emit.Store(&fn)
		done, err := f.c.mcpCalendarWrite(ctx, tb.SourceMCPClient, calendarWrite{OperationID: id, Title: "Lunch"})
		cancel()
		if err != nil || !done.OK || done.EventID != "42" {
			t.Fatalf("attempt %d lost the delivered answer: %+v %v", i, done, err)
		}
	}

	// A wait that stopped without an answer accepts none afterwards.
	w := &calendarWriteWaiter{done: make(chan calendarWriteDone, 1), ctx: context.Background(), expires: time.Now().Add(time.Minute)}
	f.c.mcp.mu.Lock()
	f.c.mcp.calendarWaits = map[string]*calendarWriteWaiter{"op-late": w}
	f.c.mcp.mu.Unlock()
	if done, err := f.c.stoppedCalendarWrite(w, "expired", errors.New("no answer")); err == nil {
		t.Fatalf("a wait with no answer reported %+v", done)
	}
	if f.c.mcpCalendarWriteDone(calendarWriteDone{OperationID: "op-late", OK: true, EventID: "42"}) {
		t.Fatal("an answer was accepted after its wait stopped")
	}
}
