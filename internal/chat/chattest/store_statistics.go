// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/statistics"
)

// WeeklyActivity implements chat.Store.
func (s *Store) WeeklyActivity(_ context.Context, starts, ends []time.Time) ([]statistics.WeekActivity, error) {
	defer s.lock()()
	out := make([]statistics.WeekActivity, len(starts))
	for i := range starts {
		in := func(t time.Time) bool { return !t.Before(starts[i]) && t.Before(ends[i]) }
		authors := map[uuid.UUID]bool{}
		for _, m := range s.data.messages {
			if in(m.CreatedAt) && m.System == nil && s.data.channels[m.ChannelID].Kind == chat.KindPublic {
				out[i].Messages++
				authors[m.AuthorID] = true
			}
		}
		out[i].Authors = slices.Collect(maps.Keys(authors))
		for _, a := range s.data.files {
			if in(a.CreatedAt) && a.DeletedAt == nil && s.data.channels[a.ChannelID].Kind == chat.KindPublic {
				out[i].UploadedBytes += a.Size
			}
		}
	}
	return out, nil
}

// StoredBytes implements chat.Store.
func (s *Store) StoredBytes(context.Context) (int64, error) {
	defer s.lock()()
	var sum int64
	for _, a := range s.data.files {
		if a.DeletedAt == nil {
			sum += a.Size
		}
	}
	return sum, nil
}

// MembersAt implements statistics.Members: every enabled account counts at
// every instant.
func (a Accounts) MembersAt(_ context.Context, at []time.Time) ([]int, error) {
	n := 0
	for _, enabled := range a {
		if enabled {
			n++
		}
	}
	out := make([]int, len(at))
	for i := range out {
		out[i] = n
	}
	return out, nil
}
