// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/riverqueue/river"

	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/queue"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/upkeep"
)

type keeper struct {
	err       error
	got       []upkeep.Job
	abandoned []uuid.UUID
}

func (k *keeper) Keep(_ context.Context, j upkeep.Job) error {
	k.got = append(k.got, j)
	return k.err
}

func (k *keeper) Abandon(_ context.Context, id uuid.UUID) error {
	k.abandoned = append(k.abandoned, id)
	return nil
}

func (*keeper) Timeout() time.Duration { return time.Minute }

// An upkeep's job has one attempt on the answers' queue: a busy channel's
// waits, and a failed one ends its run at once.
func TestAnUpkeepsJobRunsOnce(t *testing.T) {
	if opts := (args{}).InsertOpts(); opts.Queue != queue.Name || !opts.UniqueOpts.ByArgs || opts.MaxAttempts != 1 {
		t.Errorf("%+v", opts)
	}
	j := upkeep.Job{RunID: uuid.NewV7(), DocumentID: uuid.NewV7(), Since: time.Now()}
	job := &river.Job[args]{Args: args(j)}
	k := &keeper{}
	if err := NewWorker(k, time.Second).Work(t.Context(), job); err != nil || len(k.got) != 1 || k.got[0] != j {
		t.Errorf("%v, %v", err, k.got)
	}
	k.err = runs.ErrBusy
	err := NewWorker(k, time.Second).Work(t.Context(), job)
	if _, ok := errors.AsType[*river.JobSnoozeError](err); !ok || len(k.abandoned) != 0 {
		t.Errorf("busy: %v, abandoned %v", err, k.abandoned)
	}
	k.err = errors.New("database down")
	if err := NewWorker(k, time.Second).Work(t.Context(), job); err == nil || len(k.abandoned) != 1 || k.abandoned[0] != j.RunID {
		t.Errorf("failed: %v, abandoned %v", err, k.abandoned)
	}
}
