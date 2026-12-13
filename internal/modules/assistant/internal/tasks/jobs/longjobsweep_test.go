// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"testing"
	"time"
	"uuid"
)

type keptJobs struct {
	kept      map[uuid.UUID]uuid.UUID
	before    time.Time
	abandoned []uuid.UUID
}

func (k *keptJobs) LongJobsBefore(_ context.Context, before time.Time) (map[uuid.UUID]uuid.UUID, error) {
	k.before = before
	return k.kept, nil
}

func (k *keptJobs) Abandon(_ context.Context, id uuid.UUID) error {
	k.abandoned = append(k.abandoned, id)
	return nil
}

type liveReplies map[uuid.UUID]bool

func (l liveReplies) Live(context.Context, []uuid.UUID) (map[uuid.UUID]bool, error) { return l, nil }

// A long job whose River job still runs stays; one whose job is gone is
// abandoned, past the grace a new one has to be queued.
func TestTheSweepEndsTheLongJobsWithoutAJob(t *testing.T) {
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	followed, orphan := uuid.NewV7(), uuid.NewV7()
	followedReply, orphanReply := uuid.NewV7(), uuid.NewV7()
	k := &keptJobs{kept: map[uuid.UUID]uuid.UUID{followed: followedReply, orphan: orphanReply}}
	s := LongJobSweeper{Jobs: k, Live: liveReplies{followedReply: true}, After: time.Minute, Now: func() time.Time { return now }}
	ended, err := s.Sweep(t.Context())
	if err != nil || ended != 1 || len(k.abandoned) != 1 || k.abandoned[0] != orphan {
		t.Fatalf("ended %d %v, abandoned %v", ended, err, k.abandoned)
	}
	if !k.before.Equal(now.Add(-time.Minute)) {
		t.Fatalf("before %v", k.before)
	}
}
