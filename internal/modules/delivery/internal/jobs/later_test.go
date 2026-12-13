// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package jobs

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// A delayed push waits on its own queue once per push and is worked by
// the push part's handler with the ids it carries.
func TestADelayedPushIsQueuedOnceAndWorked(t *testing.T) {
	opts := args{}.InsertOpts()
	if opts.Queue != QueueName || !opts.UniqueOpts.ByArgs || !slices.Contains(opts.UniqueOpts.ByState, rivertype.JobStateScheduled) {
		t.Errorf("insert options %+v", opts)
	}
	var got []byte
	w := &Worker{run: func(_ context.Context, push []byte) error {
		got = push
		return nil
	}}
	if err := w.Work(t.Context(), &river.Job[args]{JobRow: &rivertype.JobRow{}, Args: args{Push: []byte(`{"a":1}`)}}); err != nil || string(got) != `{"a":1}` {
		t.Errorf("worked %s, %v", got, err)
	}
	if err := (&Queue{}).Schedule(t.Context(), time.Now(), nil); err == nil {
		t.Error("a queue without a client scheduled a push")
	}
}
