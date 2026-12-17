// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package definition

import (
	"slices"
	"strconv"
)

// Interval is the shortest time between two firings of a schedule, at
// the field that sets it, for the policy's shortest interval.
type Interval struct {
	Path    string
	Minutes int
}

const minutesPerDay = 24 * 60

// scheduleInterval is the shortest interval of a schedule trigger: its
// everyMinutes, or the shortest gap between its times of day, also over
// midnight when it fires on two days in a row. Clock changes are left
// out: they move a day's times by an hour at most twice a year.
func scheduleInterval(n node) (Interval, bool) {
	if every, ok := n.fields["everyMinutes"].(float64); ok {
		return Interval{Path: n.path + "/everyMinutes", Minutes: int(every)}, true
	}
	items, _ := n.fields["times"].([]any)
	var clocks []int
	for _, it := range items {
		s, _ := it.(string)
		if !timeOfDay.MatchString(s) {
			continue
		}
		h, _ := strconv.Atoi(s[:2])
		m, _ := strconv.Atoi(s[3:])
		clocks = append(clocks, h*60+m)
	}
	if len(clocks) == 0 {
		return Interval{}, false
	}
	// The same time twice is a problem of its own (checkSchedule), not an
	// interval of none.
	slices.Sort(clocks)
	clocks = slices.Compact(clocks)
	shortest := minutesPerDay
	for i := 1; i < len(clocks); i++ {
		shortest = min(shortest, clocks[i]-clocks[i-1])
	}
	if daysInARow(n) {
		shortest = min(shortest, minutesPerDay-clocks[len(clocks)-1]+clocks[0])
	}
	return Interval{Path: n.path + "/times", Minutes: shortest}, true
}

// daysInARow reports whether a schedule fires on two days in a row: every
// day, or two weekdays that follow each other; a day of the month never.
func daysInARow(n node) bool {
	if _, day := n.fields["dayOfMonth"]; day {
		return false
	}
	items, has := n.fields["weekdays"].([]any)
	if !has {
		return true
	}
	on := map[int]bool{}
	for _, it := range items {
		s, _ := it.(string)
		if i := slices.Index(weekdays, s); i >= 0 {
			on[i] = true
		}
	}
	for i := range weekdays {
		if on[i] && on[(i+1)%len(weekdays)] {
			return true
		}
	}
	return false
}
