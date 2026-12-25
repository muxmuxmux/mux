package reddit

import "testing"

// TestSigningInAgainKeepsChatRequests signs in to the same account again. The sync goes on from its
// place and does not repeat the pending chat requests, so they stay (requests.md).
func TestSigningInAgainKeepsChatRequests(t *testing.T) {
	e := startEnv(t)
	cookies := map[string]string{FieldSession: "good", FieldLoid: "l1"}
	ul, err := e.login(t, cookies)
	if err != nil {
		t.Fatal(err)
	}
	first := ul.Client.(*RedditClient)
	waitFor(t, "the first sync", func() bool { return len(first.ChatRequests()) == 1 })
	waitFor(t, "the sync position", func() bool {
		first.mu.Lock()
		defer first.mu.Unlock()
		return first.meta().NextBatch != ""
	})
	if ul, err = e.login(t, cookies); err != nil {
		t.Fatal(err)
	}
	again := ul.Client.(*RedditClient)
	if again == first {
		t.Fatal("signing in again kept the old client")
	}
	if got := again.ChatRequests(); len(got) != 1 {
		t.Fatalf("chat requests after signing in again = %+v", got)
	}
}
