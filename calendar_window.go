package aula

import (
	"fmt"
	"strings"
	"time"

	"github.com/duxweb/oro"
)

// CalendarWindow describes a half-open reporting interval and the preceding
// interval of equal calendar length. BucketSec is the nominal bucket length.
type CalendarWindow struct {
	RangeKey           string
	Start, End         time.Time
	PrevStart, PrevEnd time.Time
	BucketSec          int64
	Labels             []string
}

// ResolveCalendarWindow supports 1h, today, 7d, 30d, month and inclusive
// custom dates. Invalid input uses fallback (or 7d). Daily charts keep at
// most the latest 180 days. Dates are interpreted in now's location.
func ResolveCalendarWindow(key, startDate, endDate string, now time.Time, fallback string) CalendarWindow {
	loc := now.Location()
	today, tomorrow := oro.DayBounds(now, loc)
	key = strings.ToLower(strings.TrimSpace(key))
	start, end := today, tomorrow
	if key == "custom" {
		s, err1 := time.ParseInLocation(time.DateOnly, strings.TrimSpace(startDate), loc)
		e, err2 := time.ParseInLocation(time.DateOnly, strings.TrimSpace(endDate), loc)
		if err1 != nil || err2 != nil {
			key = fallback
		} else {
			if e.Before(s) {
				s, e = e, s
			}
			start, end = s, e.AddDate(0, 0, 1)
		}
	} else {
		switch key {
		case "1h", "today", "7d", "30d", "month":
		default:
			key = fallback
		}
	}
	switch key {
	case "1h":
		end = now.Truncate(5 * time.Minute).Add(5 * time.Minute)
		start = end.Add(-time.Hour)
		win := CalendarWindow{RangeKey: key, Start: start, End: end, PrevStart: start.Add(-time.Hour), PrevEnd: start, BucketSec: 300}
		for t := start; t.Before(end); t = t.Add(5 * time.Minute) {
			win.Labels = append(win.Labels, t.Format("15:04"))
		}
		return win
	case "today", "custom":
		if start.AddDate(0, 0, 1).Equal(end) {
			win := CalendarWindow{RangeKey: key, Start: start, End: end, PrevStart: start.AddDate(0, 0, -1), PrevEnd: start, BucketSec: 7200}
			for i := 0; i < 24; i += 2 {
				win.Labels = append(win.Labels, fmt.Sprintf("%02d:00", i))
			}
			return win
		}
	case "30d":
		start = today.AddDate(0, 0, -29)
	case "month":
		start, _ = oro.MonthBounds(today, loc)
	default:
		key, start = "7d", today.AddDate(0, 0, -6)
	}
	if minStart := end.AddDate(0, 0, -180); start.Before(minStart) {
		start = minStart
	}
	win := CalendarWindow{RangeKey: key, Start: start, End: end, PrevEnd: start, BucketSec: 86400}
	for t := start; t.Before(end); t = t.AddDate(0, 0, 1) {
		win.Labels = append(win.Labels, t.Format("01-02"))
	}
	win.PrevStart = start.AddDate(0, 0, -len(win.Labels))
	return win
}

// BucketIndex returns the local calendar bucket of t, or -1 outside the
// interval. Daily and two-hour labels follow wall time across DST transitions.
func (win CalendarWindow) BucketIndex(t time.Time) int {
	if t.Before(win.Start) || !t.Before(win.End) {
		return -1
	}
	local := t.In(win.Start.Location())
	switch win.BucketSec {
	case 300:
		return int(t.Sub(win.Start) / (5 * time.Minute))
	case 7200:
		return local.Hour() / 2
	default:
		date := func(t time.Time) time.Time { y, m, d := t.Date(); return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
		return int(date(local).Sub(date(win.Start)) / (24 * time.Hour))
	}
}
