// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

type importer struct {
	err       error
	got       []importArgs
	abandoned []uuid.UUID
}

func (i *importer) Import(_ context.Context, connectorID, requestedBy, keyID uuid.UUID) error {
	i.got = append(i.got, importArgs{ConnectorID: connectorID, RequestedBy: requestedBy, KeyID: keyID})
	return i.err
}

func (i *importer) Abandon(_ context.Context, id uuid.UUID) error {
	i.abandoned = append(i.abandoned, id)
	return nil
}

func (*importer) Timeout() time.Duration { return time.Minute }

// An import's job names the connector and who asked, waits or runs once
// per connector, and marks the import failed after its last attempt.
func TestAnImportsJobIsWorkedAsThePersonWhoAsked(t *testing.T) {
	if opts := (importArgs{}).InsertOpts(); opts.Queue != QueueName || !opts.UniqueOpts.ByArgs || opts.MaxAttempts != MaxAttempts {
		t.Errorf("%+v", opts)
	}
	args := importArgs{ConnectorID: uuid.NewV7(), RequestedBy: uuid.NewV7()}
	at := func(attempt int) *river.Job[importArgs] {
		return &river.Job[importArgs]{JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: MaxAttempts}, Args: args}
	}
	i := &importer{}
	w := NewImportWorker(i)
	if err := w.Work(t.Context(), at(1)); err != nil || len(i.got) != 1 || i.got[0] != args {
		t.Errorf("%v, %v", err, i.got)
	}
	i.err = errors.New("server down")
	if err := w.Work(t.Context(), at(1)); err == nil || len(i.abandoned) != 0 {
		t.Errorf("first attempt: %v, abandoned %v", err, i.abandoned)
	}
	if err := w.Work(t.Context(), at(MaxAttempts)); err == nil || len(i.abandoned) != 1 || i.abandoned[0] != args.ConnectorID {
		t.Errorf("last attempt: %v, abandoned %v", err, i.abandoned)
	}
	if w.Timeout(at(1)) != time.Minute {
		t.Error("timeout")
	}
	if err := (&Queue{}).EnqueueImport(t.Context(), args.ConnectorID, args.RequestedBy, uuid.UUID{}); err == nil {
		t.Error("a queue without client enqueued")
	}
}
