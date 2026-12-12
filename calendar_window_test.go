package aula

import (
	"testing"
	"time"
)

func TestCalendarWindow(t *testing.T) {
	now := time.Date(2026, 6, 3, 12, 13, 0, 0, time.UTC)
	for _, c := range []struct {
		key, start, end, fallback, want string
		count                           int
	}{
		{"", "", "", "1h", "1h", 12},
		{"custom", "bad", "", "7d", "7d", 7},
		{"month", "", "", "7d", "month", 3},
		{"custom", "2026-05-30", "2026-05-27", "7d", "custom", 4},
		{"custom", "2024-02-01", "2026-05-27", "7d", "custom", 180},
		{"custom", "2026-05-27", "2026-05-27", "7d", "custom", 12},
	} {
		w := ResolveCalendarWindow(c.key, c.start, c.end, now, c.fallback)
		if w.RangeKey != c.want || len(w.Labels) != c.count || w.BucketIndex(w.Start) != 0 || w.BucketIndex(w.End) != -1 || w.BucketIndex(w.End.Add(-time.Nanosecond)) != c.count-1 || !w.PrevEnd.Equal(w.Start) {
			t.Fatalf("%+v: %+v", c, w)
		}
	}
}

func TestCalendarWindowDST(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 8, 13, 0, 0, 0, loc)
	w := ResolveCalendarWindow("today", "", "", now, "7d")
	if w.End.Sub(w.Start) != 23*time.Hour || w.BucketIndex(now) != 6 || w.PrevStart.Hour() != 0 {
		t.Fatal(w)
	}
	w = ResolveCalendarWindow("custom", "2026-03-07", "2026-03-10", now, "7d")
	if w.BucketIndex(time.Date(2026, 3, 9, 0, 1, 0, 0, loc)) != 2 || w.PrevStart.Hour() != 0 {
		t.Fatal(w)
	}
}
