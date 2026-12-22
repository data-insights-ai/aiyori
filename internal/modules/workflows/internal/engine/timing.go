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
	for d := range horizon {
		date := time.Date(local.Year(), local.Month(), local.Day()+d, 0, 0, 0, 0, zone)
		if byDay && date.Day() != day {
			continue
		}
		if !byDay && len(days) > 0 && !slices.Contains(days, weekday(date)) {
			continue
		}
		for _, c := range times {
			at := time.Date(date.Year(), date.Month(), date.Day(), c/60, c%60, 0, 0, zone)
			if at.After(after) {
				return at.UTC(), true
			}
		}
	}
	return time.Time{}, false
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
