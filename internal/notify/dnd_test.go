// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/notifytest"
)

func TestScheduleReadsInThePersonsTimeZone(t *testing.T) {
	vienna, _ := time.LoadLocation("Europe/Vienna")
	st := notify.DefaultSettings(uuid.NewV7())
	st.TimeZone, st.Schedule = "Europe/Vienna", notifytest.Workdays(9*60, 17*60)
	cases := []struct {
		name   string
		at     time.Time
		active bool
		change time.Time
	}{
		{"friday at work", time.Date(2026, 11, 27, 10, 0, 0, 0, vienna), false, time.Date(2026, 11, 27, 17, 0, 0, 0, vienna)},
		{"friday evening", time.Date(2026, 11, 27, 18, 0, 0, 0, vienna), true, time.Date(2026, 11, 30, 9, 0, 0, 0, vienna)},
		{"saturday", time.Date(2026, 11, 28, 12, 0, 0, 0, vienna), true, time.Date(2026, 11, 30, 9, 0, 0, 0, vienna)},
		// Summer time ends on 25 October 2026: 09:00 is still 09:00 local.
		{"over the clock change", time.Date(2026, 10, 24, 12, 0, 0, 0, vienna), true, time.Date(2026, 10, 26, 9, 0, 0, 0, vienna)},
	}
	for _, c := range cases {
		got := st.Status(c.at)
		if got.Active != c.active || !got.ChangesAt.Equal(c.change) {
			t.Errorf("%s: active %v until %v, want %v until %v", c.name, got.Active, got.ChangesAt, c.active, c.change)
		}
		if c.active && got.Reason != notify.ReasonSchedule {
			t.Errorf("%s: reason %q, want schedule", c.name, got.Reason)
		}
	}
}

func TestManualDoNotDisturbEndsIntoTheSchedule(t *testing.T) {
	now := time.Date(2026, 11, 27, 16, 0, 0, 0, time.UTC)
	st := notify.DefaultSettings(uuid.NewV7())
	st.DNDUntil = now.Add(30 * time.Minute)
	if got := st.Status(now); !got.Active || got.Reason != notify.ReasonManual || !got.ChangesAt.Equal(st.DNDUntil) {
		t.Errorf("manual: %+v, want on until %v", got, st.DNDUntil)
	}
	// Ending at 16:30 inside quiet hours from 16:00: it stays on until Monday.
	st.Schedule = notifytest.Workdays(9*60, 16*60)
	want := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	if got := st.Status(now); !got.Active || !got.ChangesAt.Equal(want) {
		t.Errorf("with schedule: %+v, want on until %v", got, want)
	}
	if got := notify.DefaultSettings(uuid.NewV7()).Status(now); got.Active || !got.ChangesAt.IsZero() {
		t.Errorf("defaults: %+v, want off for good", got)
	}
}

// sundays has notification hours on Sundays only.
func sundays(start, end int) notify.Settings {
	s := notify.Settings{TimeZone: "Europe/Vienna", Schedule: notify.Schedule{Enabled: true}}
	s.Schedule.Days[time.Sunday] = &notify.Hours{Start: start, End: end}
	return s
}

// Vienna, 29 March 2026: the clock jumps from 02:00 to 03:00, over hours
// that start at 02:30. They start with the jump, at 01:00 UTC.
func TestHoursStartingInTheSpringGapStartWithTheJump(t *testing.T) {
	s := sundays(150, 18*60)
	now := time.Date(2026, 3, 29, 0, 30, 0, 0, time.UTC) // 01:30 in Vienna
	st := s.Status(now)
	if want := time.Date(2026, 3, 29, 1, 0, 0, 0, time.UTC); !st.Active || !st.ChangesAt.Equal(want) {
		t.Errorf("Status = %+v, want on until %v", st, want)
	}
}

// Vienna, 25 October 2026: the clock goes back from 03:00 to 02:00, so
// hours that end at 02:30 end twice, and start again in between.
func TestHoursEndingInTheAutumnOverlapEndTwice(t *testing.T) {
	s := sundays(0, 150)
	for _, c := range []struct {
		now, changes time.Time
		active       bool
	}{
		{utc(2026, 10, 25, 0, 15), utc(2026, 10, 25, 0, 30), false}, // 02:15 summer time
		{utc(2026, 10, 25, 0, 45), utc(2026, 10, 25, 1, 0), true},   // 02:45 summer time
		{utc(2026, 10, 25, 1, 10), utc(2026, 10, 25, 1, 30), false}, // 02:10 winter time
	} {
		if st := s.Status(c.now); st.Active != c.active || !st.ChangesAt.Equal(c.changes) {
			t.Errorf("Status at %v = %+v, want active %v until %v", c.now, st, c.active, c.changes)
		}
	}
}

func utc(y int, m time.Month, d, h, minute int) time.Time {
	return time.Date(y, m, d, h, minute, 0, 0, time.UTC)
}
