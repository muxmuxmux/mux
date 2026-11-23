// Package dedup will cluster items into activities (see dedup.md).
//
// Calendar, Zoom and email sources are not part of this build, so no item produces activity keys
// yet. Keys returns none; the most_activity tables exist so later sources can fill them.
package dedup

import "most/core/store"

// Key is one activity match key, such as an iCalUID or a Zoom meeting id plus occurrence start.
type Key struct {
	Type  string
	Value string
}

// Keys returns the activity keys an item yields. Chat messages yield none.
func Keys(it *store.Item) []Key {
	return nil
}
