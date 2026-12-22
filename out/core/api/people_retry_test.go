package api

import (
	"context"
	"testing"
	"time"
)

func TestPeopleRebuildRetryQueuesWithoutAnIndependentChange(t *testing.T) {
	dirty := make(chan struct{}, 1)
	// The failed pass already consumed the snapshot's sole change notification.
	if !retryPeopleRebuild(t.Context(), dirty, 0) {
		t.Fatal("failed projection did not schedule a retry")
	}
	select {
	case <-dirty:
	default:
		t.Fatal("unchanged durable snapshot had no pending rebuild")
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if retryPeopleRebuild(stopped, dirty, time.Hour) || len(dirty) != 0 {
		t.Fatal("shutdown scheduled a new rebuild")
	}
}
