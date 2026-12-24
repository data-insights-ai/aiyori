// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package memorytest

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

func entriesFound(t *testing.T, s memory.Store) {
	channel := uuid.NewV7()
	entry := func(text string, minute int) memory.Entry {
		e := confirmed(newEntry(channel, day))
		e.Text, e.UpdatedAt = text, day.Add(time.Duration(minute)*time.Minute)
		return e
	}
	launch, done, waits := entry("The launch is on Friday", 1), entry("Launches need a plán", 2), entry("launch it", 3)
	acts, elsewhere := entry("Launch notes", 4), entry("launch", 5)
	done.Kind, done.ClosedAt = memory.KindQuestion, day.Add(time.Hour)
	waits.State, waits.ConfirmedBy, waits.ConfirmedAt = memory.StateProposed, uuid.UUID{}, time.Time{}
	acts.State, acts.ConfirmedBy, acts.ConfirmedAt, acts.Acting = memory.StateProposed, uuid.UUID{}, time.Time{}, true
	elsewhere.ChannelID = uuid.NewV7()
	insert(t, s, launch, done, waits, acts, elsewhere)
	for _, c := range []struct {
		name   string
		change func(*search.TextQuery)
		want   []uuid.UUID
	}{
		{"one word", func(*search.TextQuery) {}, []uuid.UUID{acts.ID, done.ID, launch.ID}},
		{"the newest alone", func(q *search.TextQuery) { q.Limit = 1 }, []uuid.UUID{acts.ID}},
		{"every word, without accents", func(q *search.TextQuery) { q.Words = []string{"launch", "plan"} }, []uuid.UUID{done.ID}},
		{"any word", func(q *search.TextQuery) { q.Words, q.Any = []string{"plan", "friday"}, true }, []uuid.UUID{done.ID, launch.ID}},
		{"the most words before the limit", func(q *search.TextQuery) {
			q.Words, q.Any, q.ByRank, q.Limit = []string{"launch", "friday"}, true, true, 1
		}, []uuid.UUID{launch.ID}},
		{"a phrase", func(q *search.TextQuery) { q.Words, q.Limit = []string{"is on friday"}, 1 }, []uuid.UUID{launch.ID}},
		{"by time", func(q *search.TextQuery) { q.Since, q.Until = done.UpdatedAt, acts.UpdatedAt }, []uuid.UUID{done.ID}},
	} {
		q := search.TextQuery{Words: []string{"launch"}, ChannelIDs: []uuid.UUID{channel}, Limit: 10}
		c.change(&q)
		got, err := s.FindEntries(t.Context(), q)
		if err != nil || !slices.Equal(ids(got), c.want) {
			t.Errorf("%s: %v, %v; want %v", c.name, ids(got), err, c.want)
		}
	}
}
