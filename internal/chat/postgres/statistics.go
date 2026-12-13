// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"context"
	"time"

	"github.com/data-insights-ai/aiyori/internal/chat/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/chat/statistics"
)

// WeeklyActivity implements chat.Store. The rows come by start; they are
// matched to starts by microsecond, the database's precision.
func (s *Store) WeeklyActivity(ctx context.Context, starts, ends []time.Time) ([]statistics.WeekActivity, error) {
	messages, err := s.q(ctx).WeeklyMessages(ctx, gen.WeeklyMessagesParams{Starts: starts, Ends: ends})
	if err != nil {
		return nil, err
	}
	uploads, err := s.q(ctx).WeeklyUploads(ctx, gen.WeeklyUploadsParams{Starts: starts, Ends: ends})
	if err != nil {
		return nil, err
	}
	byStart := make(map[int64]*statistics.WeekActivity, len(starts))
	out := make([]statistics.WeekActivity, len(starts))
	for i, start := range starts {
		byStart[start.UnixMicro()] = &out[i]
	}
	for _, m := range messages {
		if a := byStart[m.Start.UnixMicro()]; a != nil {
			a.Messages, a.Authors = int(m.Messages), m.Authors
		}
	}
	for _, u := range uploads {
		if a := byStart[u.Start.UnixMicro()]; a != nil {
			a.UploadedBytes = u.Bytes
		}
	}
	return out, nil
}

// StoredBytes implements chat.Store.
func (s *Store) StoredBytes(ctx context.Context) (int64, error) { return s.q(ctx).StoredBytes(ctx) }
