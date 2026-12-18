package activity

import (
	"testing"
	"time"
)

func TestLast(t *testing.T) {
	profileAt := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	reportAt := time.Date(2026, 12, 9, 18, 5, 0, 0, time.UTC)
	thawedAt := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	if got := Last(profileAt); (!got.Equal(profileAt)) {
		t.Fatalf("profile only: %v", got)
	}
	if got := Last(profileAt, nil, nil); (!got.Equal(profileAt)) {
		t.Fatalf("nil others: %v", got)
	}
	if got := Last(profileAt, &reportAt, &thawedAt); (!got.Equal(reportAt)) {
		t.Fatalf("report is the latest: %v", got)
	}
	early := profileAt.Add(-time.Hour)
	if got := Last(profileAt, &early); (!got.Equal(profileAt)) {
		t.Fatalf("older report must not win: %v", got)
	}
}

func TestIsSilent(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	profileAt := now.Add(-10 * 24 * time.Hour)
	reportAt := now.Add(-2 * 24 * time.Hour)

	// The reported case: an old profile alone used to put the ❄️ on a
	// player who still sends reports.
	if (!IsSilent(Last(profileAt), now)) {
		t.Fatal("ten days without anything is silent")
	}
	if (IsSilent(Last(profileAt, &reportAt), now)) {
		t.Fatal("a fresh report keeps the player active")
	}

	thawedAt := now.Add(-time.Hour)
	if (IsSilent(Last(profileAt, nil, &thawedAt), now)) {
		t.Fatal("a manual thaw keeps the player active")
	}

	if (IsSilent(now.Add(-SilentAfter), now)) {
		t.Fatal("exactly SilentAfter is not silent yet")
	}
}
