// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package engine

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// horizon bounds the search for a schedule's next time: a day of the
// month that some months lack (the 31st) is found within a year.
const horizon = 400

// NextFire is the first time after after that a schedule trigger fires;
// false for a trigger that never does. A schedule that missed times
// while the server was down fires once for them, at the next round, and
// then from the first time after that round (docs/explanation/workflows.md, "Triggers").
func NextFire(trigger map[string]any, after time.Time) (time.Time, bool) {
	if every, ok := number(trigger["everyMinutes"]); ok && every > 0 {
		step := time.Duration(every) * time.Minute
		return after.Truncate(step).Add(step), true
	}
	name := text(trigger["timeZone"])
	zone, err := time.LoadLocation(name)
	if err != nil || name == "" || name == "Local" {
		return time.Time{}, false
	}
	times := clocks(trigger["times"])
	if len(times) == 0 {
		return time.Time{}, false
	}
	days := texts(trigger["weekdays"])
	day, byDay := number(trigger["dayOfMonth"])
	local := after.In(zone)
	// The days are counted in UTC, which has every midnight; a zone whose
	// clocks change at midnight does not, and would skip or shift a day.
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	for d := range horizon {
		date := today.AddDate(0, 0, d)
		if byDay && date.Day() != day {
			continue
		}
		if !byDay && len(days) > 0 && !slices.Contains(days, weekday(date)) {
			continue
		}
		if first := firstOn(date, times, zone, after); !first.IsZero() {
			return first.UTC(), true
		}
	}
	return time.Time{}, false
}

// firstOn is the first of times on date in zone that is after after, zero
// for none: a time the clocks skip moves past a later one of the day.
func firstOn(date time.Time, times []int, zone *time.Location, after time.Time) time.Time {
	var first time.Time
	for _, c := range times {
		at := onDay(date, c, zone)
		if at.After(after) && (first.IsZero() || at.Before(first)) {
			first = at
		}
	}
	return first
}

// onDay is the time of day clock, in minutes after midnight, on date in
// zone. A time the clocks skip that day is as much later as they skip: 02:30
// is 03:30 when they go from 02:00 to 03:00. One they repeat is the first.
func onDay(date time.Time, clock int, zone *time.Location) time.Time {
	wall := date.Add(time.Duration(clock) * time.Minute)
	at := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), 0, 0, zone)
	if at.Hour() == wall.Hour() && at.Minute() == wall.Minute() {
		return at
	}
	_, before := at.Add(-24 * time.Hour).Zone()
	return wall.Add(-time.Duration(before) * time.Second).In(zone)
}

// WaitUntil is when a wait step that starts at now ends: after its
// minutes, or at the next time of day in its zone.
func WaitUntil(fields map[string]any, now time.Time) time.Time {
	if m, ok := number(fields["minutes"]); ok {
		return now.Add(time.Duration(m) * time.Minute)
	}
	next, ok := NextFire(map[string]any{"times": []any{fields["until"]}, "timeZone": fields["timeZone"]}, now)
	if !ok {
		return now
	}
	return next
}

func weekday(t time.Time) string { return strings.ToLower(t.Weekday().String()[:3]) }

// clocks are the times of day as minutes after midnight, in order.
func clocks(v any) []int {
	var out []int
	for _, s := range texts(v) {
		h, errH := strconv.Atoi(s[:min(2, len(s))])
		m, errM := strconv.Atoi(s[min(3, len(s)):])
		if errH == nil && errM == nil && len(s) == 5 {
			out = append(out, h*60+m)
		}
	}
	slices.Sort(out)
	return out
}

func texts(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, it := range items {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

func number(v any) (int, bool) {
	f, ok := v.(float64)
	return int(f), ok
}
