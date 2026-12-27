package networks

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestBridgeDependenciesReviewedRecently(t *testing.T) {
	const maxReviewAgeDays = 45
	const datePrefix = "# bridge_reviewed_at: "
	lock, err := os.ReadFile("../../deps.lock")
	if err != nil {
		t.Fatal(err)
	}
	var recordedDate string
	for _, line := range strings.Split(string(lock), "\n") {
		if date, ok := strings.CutPrefix(line, datePrefix); ok {
			recordedDate = date
			break
		}
	}
	reviewDate, err := time.Parse(time.DateOnly, recordedDate)
	if err != nil {
		t.Fatalf("out/deps.lock bridge_reviewed_at must be a UTC calendar date (YYYY-MM-DD), got %q", recordedDate)
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	if reviewDate.After(today) {
		t.Fatalf("out/deps.lock bridge_reviewed_at is in the future: %s", recordedDate)
	}
	if today.After(reviewDate.AddDate(0, 0, maxReviewAgeDays)) {
		t.Fatalf("mautrix bridge dependencies were last reviewed on %s (more than %d days ago). Compare the upstream tags and branches with out/deps.lock, apply compatible updates, and record the UTC review date.", recordedDate, maxReviewAgeDays)
	}
}
