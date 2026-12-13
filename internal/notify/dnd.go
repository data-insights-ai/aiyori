// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify

import (
	"slices"
	"time"
)

// Reason is why do not disturb is on.
type Reason string

// The reasons: turned on by hand, or outside the schedule's hours.
const (
	ReasonManual   Reason = "manual"
	ReasonSchedule Reason = "schedule"
)

// lookahead is how far Status looks for the next change: a schedule
// repeats weekly, so a week and a day finds every one it has.
const lookahead = 8

// Status is whether do not disturb is on and when that changes next; a
// zero ChangesAt means not within a week.
type Status struct {
	Active    bool
	Reason    Reason
	ChangesAt time.Time
}

// Status computes do not disturb at now.
func (s Settings) Status(now time.Time) Status {
	loc := s.Location()
	reason := s.QuietAt(now, loc)
	st := Status{Active: reason != "", Reason: reason}
	for _, at := range s.boundaries(now, loc) {
		if (s.QuietAt(at, loc) != "") != st.Active {
			st.ChangesAt = at
			break
		}
	}
	return st
}

// QuietAt is why do not disturb is on at t, empty when it is off.
func (s Settings) QuietAt(t time.Time, loc *time.Location) Reason {
	if t.Before(s.DNDUntil) {
		return ReasonManual
	}
	if s.Schedule.Enabled && !s.Schedule.allows(t.In(loc)) {
		return ReasonSchedule
	}
	return ""
}

// allows reports whether local, a time in the person's zone, lies in that
// day's hours.
func (sc Schedule) allows(local time.Time) bool {
	h := sc.Days[local.Weekday()]
	if h == nil {
		return false
	}
	minute := local.Hour()*60 + local.Minute()
	return minute >= h.Start && minute < h.End
}

// boundaries lists, after now and in order, every instant within the
// lookahead where do not disturb may turn on or off.
func (s Settings) boundaries(now time.Time, loc *time.Location) []time.Time {
	var out []time.Time
	if s.DNDUntil.After(now) {
		out = append(out, s.DNDUntil)
	}
	if s.Schedule.Enabled {
		out = append(out, withDaylightSaving(s.Schedule.boundaries(now.In(loc)), now, loc)...)
	}
	out = slices.DeleteFunc(out, func(t time.Time) bool { return !t.After(now) })
	slices.SortFunc(out, time.Time.Compare)
	return out
}

// boundaries are each day's midnight, start and end from local's day on.
// time.Date normalizes the minutes; withDaylightSaving adds what that
// misses at a change of the clock.
func (sc Schedule) boundaries(local time.Time) []time.Time {
	var out []time.Time
	y, m, d := local.Date()
	for day := range lookahead {
		midnight := time.Date(y, m, d+day, 0, 0, 0, 0, local.Location())
		out = append(out, midnight)
		if h := sc.Days[midnight.Weekday()]; h != nil {
			out = append(out,
				time.Date(y, m, d+day, 0, h.Start, 0, 0, local.Location()),
				time.Date(y, m, d+day, 0, h.End, 0, 0, local.Location()))
		}
	}
	return out
}

// withDaylightSaving adds to the schedule's boundaries what a change of
// the clock makes: the change itself, where the hours start or end when
// the clock jumps over a start or end (spring), and the second instant of
// a start or end the clock passes twice (autumn).
func withDaylightSaving(bounds []time.Time, now time.Time, loc *time.Location) []time.Time {
	changes, shifts := clockChanges(now.In(loc), now.AddDate(0, 0, lookahead))
	out := slices.Concat(bounds, changes)
	for _, b := range bounds {
		wall := b.In(loc)
		for _, d := range shifts {
			for _, t := range []time.Time{b.Add(d), b.Add(-d)} {
				if l := t.In(loc); l.Hour() == wall.Hour() && l.Minute() == wall.Minute() {
					out = append(out, t)
				}
			}
		}
	}
	return out
}

// clockChanges are the instants from local to until where the zone's
// offset changes, and by how much each time.
func clockChanges(local, until time.Time) (changes []time.Time, shifts []time.Duration) {
	for t := local; ; {
		_, end := t.ZoneBounds()
		if end.IsZero() || end.After(until) {
			return changes, shifts
		}
		_, before := end.Add(-time.Second).Zone()
		_, after := end.Zone()
		changes = append(changes, end)
		shifts = append(shifts, (time.Duration(after-before) * time.Second).Abs())
		t = end
	}
}
