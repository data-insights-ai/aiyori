// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package orphans_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/orphans"
)

var errPause = errors.New("the database is away")

// workspace answers the ports: every workflow of its list lost its owner,
// and the one with id failing cannot be paused.
type workspace struct {
	list           []workflows.Workflow
	failing        uuid.UUID
	paused, idling []uuid.UUID
}

func (w *workspace) All(_ context.Context, after uuid.UUID, limit int) ([]workflows.Workflow, error) {
	from := 0
	if after != (uuid.UUID{}) {
		from = slices.IndexFunc(w.list, func(wf workflows.Workflow) bool { return wf.ID == after }) + 1
	}
	return w.list[from:min(from+limit, len(w.list))], nil
}

func (w *workspace) OwnedBy(context.Context, uuid.UUID) ([]workflows.Workflow, error) {
	return w.list, nil
}

func (w *workspace) Pause(_ context.Context, wf workflows.Workflow, reason string, _ time.Time) error {
	if wf.ID == w.failing || reason != workflows.ErrorOwnerLost {
		return errPause
	}
	w.paused = append(w.paused, wf.ID)
	return nil
}

func (*workspace) Actor(context.Context, workflows.Workflow, uuid.UUID) (context.Context, string, error) {
	return nil, workflows.ErrorOwnerLost, nil
}

func (w *workspace) LeaveIdle(_ context.Context, wf workflows.Workflow, _ uuid.UUID) {
	w.idling = append(w.idling, wf.ID)
}

// The round reads every page and goes on past a workflow it cannot pause,
// which it names; a paused one is left alone. What losing an owner is, the
// tests of the runs check (internal/runs/orphans_test.go).
func TestTheRoundPausesEveryOrphan(t *testing.T) {
	w := &workspace{}
	var want []uuid.UUID
	for i := range 250 {
		wf := workflows.Workflow{ID: uuid.NewV7(), Scope: workflows.ScopeChannel, ChannelID: uuid.NewV7(), Enabled: i != 7}
		w.list = append(w.list, wf)
		switch i {
		case 7: // paused already
		case 120:
			w.failing = wf.ID
		default:
			want = append(want, wf.ID)
		}
	}
	s := &orphans.Service{Store: w, Definitions: w, Runs: w}
	n, err := s.PauseOrphaned(t.Context())
	if n != len(want) || !errors.Is(err, errPause) {
		t.Errorf("paused %d of %d, %v", n, len(want), err)
	}
	if !slices.Equal(w.paused, want) || !slices.Equal(w.idling, want) {
		t.Errorf("paused %d and left %d places, want %d", len(w.paused), len(w.idling), len(want))
	}
}
