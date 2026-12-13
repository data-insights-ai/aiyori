// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package statistics

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// DefaultWeeks and MaxWeeks bound how far back the statistics go.
const (
	DefaultWeeks = 12
	MaxWeeks     = 52
)

// Activity is what happened in a period: aggregates only, never content.
// It counts public channels only, so the statistics say nothing about
// private and direct conversations.
type Activity struct {
	Messages int
	// Authors is how many people posted; assistants and service accounts
	// do not count.
	Authors int
	// UploadedBytes is the size of the files uploaded then and still stored.
	UploadedBytes int64
}

// WeekActivity is a period as the store sums it up: the authors by id, so
// the service can keep the people among them.
type WeekActivity struct {
	Messages      int
	Authors       []uuid.UUID
	UploadedBytes int64
}

// WeekStatistics is one week of the workspace.
type WeekStatistics struct {
	Start time.Time
	// Members is how many people had an enabled account at the end of
	// the week (now, for the current one).
	Members int
	Activity
}

// Statistics is the workspace's use per week, oldest first.
type Statistics struct {
	TimeZone    string
	StoredBytes int64
	Weeks       []WeekStatistics
}

// Statistics sums up the last weeks, the current one included; only admins
// may. Weeks start on Monday at midnight in the workspace's time zone.
func (s *Service) Statistics(ctx context.Context, weeks int) (Statistics, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Statistics{}, err
	}
	if !p.ActsAsAdmin() {
		return Statistics{}, chat.ErrForbidden
	}
	if weeks == 0 {
		weeks = DefaultWeeks
	}
	if weeks < 1 || weeks > MaxWeeks {
		return Statistics{}, fmt.Errorf("%w: weeks: 1 to %d", chat.ErrInvalidInput, MaxWeeks)
	}
	rules, err := s.k.Rules(ctx)
	if err != nil {
		return Statistics{}, err
	}
	starts, ends := weekSpans(s.k.Now(), rules.Location(), weeks)
	return s.statistics(ctx, rules.TimeZone, starts, ends)
}

func (s *Service) statistics(ctx context.Context, zone string, starts, ends []time.Time) (Statistics, error) {
	activity, err := s.store.WeeklyActivity(ctx, starts, ends)
	if err != nil {
		return Statistics{}, fmt.Errorf("sum up activity: %w", err)
	}
	members, err := s.members.MembersAt(ctx, ends)
	if err != nil {
		return Statistics{}, fmt.Errorf("count members: %w", err)
	}
	stored, err := s.store.StoredBytes(ctx)
	if err != nil {
		return Statistics{}, fmt.Errorf("sum up storage: %w", err)
	}
	people, err := s.people(ctx, activity)
	if err != nil {
		return Statistics{}, err
	}
	out := Statistics{TimeZone: zone, StoredBytes: stored, Weeks: make([]WeekStatistics, len(starts))}
	for i, start := range starts {
		a := activity[i]
		authors := 0
		for _, id := range a.Authors {
			if people[id] {
				authors++
			}
		}
		week := WeekStatistics{Start: start, Members: members[i]}
		week.Messages, week.Authors, week.UploadedBytes = a.Messages, authors, a.UploadedBytes
		out.Weeks[i] = week
	}
	return out, nil
}

// people tells which of the weeks' authors are people, in one lookup.
func (s *Service) people(ctx context.Context, weeks []WeekActivity) (map[uuid.UUID]bool, error) {
	var ids []uuid.UUID
	for _, w := range weeks {
		ids = append(ids, w.Authors...)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	kinds, err := s.k.Accounts().Kinds(ctx, slices.Compact(ids))
	if err != nil {
		return nil, fmt.Errorf("look up the authors: %w", err)
	}
	people := make(map[uuid.UUID]bool, len(kinds))
	for id, kind := range kinds {
		people[id] = kind == identity.KindPerson
	}
	return people, nil
}

// weekSpans returns the starts and ends of the last n weeks in loc, oldest
// first; the current week ends now. Days are counted on the calendar, so a
// week with a change to or from summer time is still one week.
func weekSpans(now time.Time, loc *time.Location, n int) (starts, ends []time.Time) {
	local := now.In(loc)
	sinceMonday := (int(local.Weekday()) + 6) % 7
	monday := time.Date(local.Year(), local.Month(), local.Day()-sinceMonday, 0, 0, 0, 0, loc)
	starts, ends = make([]time.Time, n), make([]time.Time, n)
	for i := range n {
		start := monday.AddDate(0, 0, -7*(n-1-i))
		starts[i], ends[i] = start, start.AddDate(0, 0, 7)
	}
	ends[n-1] = now
	return starts, ends
}
