package gphotos

import (
	"context"
	"fmt"
	"strings"

	"most/core/store"
)

// The Accounts page entry (google-photos.md "On the Accounts page"): one account, gphotos:takeout,
// whose status line is the index in numbers.

// AccountState is the account's state while it holds an index or waits for one.
const AccountState = "CONNECTED"

// EnsureAccount creates the Google Photos account if there is none, and refreshes its status.
func EnsureAccount(ctx context.Context, st *store.Store) error {
	if err := st.UpsertAccount(ctx, &store.Account{ID: AccountID, Kind: "photos", Network: Network, LoginID: "takeout",
		RemoteName: "Google Photos", State: AccountState}); err != nil {
		return err
	}
	return RefreshAccount(ctx, st)
}

// RefreshAccount sets the account's status line: "934 photos · 11 people · 32 places", and the
// parts being read. It does nothing without the account.
func RefreshAccount(ctx context.Context, st *store.Store) error {
	s, err := IndexStats(ctx, st)
	if err != nil {
		return err
	}
	ps, err := Parts(ctx, st)
	if err != nil {
		return err
	}
	_, err = st.SetAccountState(ctx, AccountID, AccountState, "", StatusLine(s, ps), "")
	return err
}

// StatusLine is the account's status in words.
func StatusLine(s Stats, parts []*Part) string {
	if s.Photos == 0 && len(parts) == 0 {
		return "No export read yet"
	}
	line := plural(s.Photos, "photo", "photos") + " · " + plural(s.People, "person", "people") + " · " + plural(s.Places, "place", "places")
	var reading, waiting, failed, done int
	for _, p := range parts {
		switch p.State {
		case StateReading:
			reading++
		case StateWaiting, StateQueued:
			waiting++
		case StateFailed, StateSignIn:
			failed++
		case StateDone:
			done++
		}
	}
	var extra []string
	if reading+waiting > 0 {
		extra = append(extra, fmt.Sprintf("reading %d of %d parts", done+1, done+reading+waiting))
	}
	if failed > 0 {
		extra = append(extra, fmt.Sprintf("%d need attention", failed))
	}
	if len(extra) > 0 {
		line += " · " + strings.Join(extra, " · ")
	}
	return line
}

// RemoveAccount deletes the account; Forget calls it.
func RemoveAccount(ctx context.Context, st *store.Store) error {
	return st.DeleteAccountData(ctx, AccountID)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
