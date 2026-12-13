// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package httpapi

import (
	"fmt"
	"slices"
	"time"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// weekdays are the API's names, indexed by time.Weekday.
var weekdays = [7]api.Weekday{
	api.WeekdaySunday, api.WeekdayMonday, api.WeekdayTuesday, api.WeekdayWednesday, api.WeekdayThursday, api.WeekdayFriday, api.WeekdaySaturday,
}

// order lists the days as the API does, Monday first.
var order = []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday}

func toSchedule(s notify.Schedule) api.NotificationSchedule {
	out := api.NotificationSchedule{Enabled: s.Enabled, Days: []api.ScheduleDay{}}
	for _, d := range order {
		if h := s.Days[d]; h != nil {
			out.Days = append(out.Days, api.ScheduleDay{Day: weekdays[d], Start: clock(h.Start), End: clock(h.End)})
		}
	}
	return out
}

func fromSchedule(in api.NotificationSchedule) (notify.Schedule, error) {
	out := notify.Schedule{Enabled: in.Enabled}
	for _, d := range in.Days {
		i := slices.Index(weekdays[:], d.Day)
		start, okStart := minutes(d.Start)
		end, okEnd := minutes(d.End)
		if i < 0 || out.Days[i] != nil || !okStart || !okEnd {
			return notify.Schedule{}, fmt.Errorf("%w: schedule: each weekday once, with HH:MM times", notify.ErrInvalidInput)
		}
		out.Days[i] = &notify.Hours{Start: start, End: end}
	}
	return out, nil
}

func clock(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// minutes reads HH:MM, up to 24:00.
func minutes(s string) (int, bool) {
	var h, m int
	if n, err := fmt.Sscanf(s, "%2d:%2d", &h, &m); err != nil || n != 2 || len(s) != 5 || h < 0 || m < 0 || m > 59 || h*60+m > 24*60 {
		return 0, false
	}
	return h*60 + m, true
}
