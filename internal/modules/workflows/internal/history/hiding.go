// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package history

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// DataSets are what a run may have filled; the datasets module answers it.
type DataSets interface {
	// ReadsRuns is since when the caller may read what a workflow's runs
	// write into the data sets ids: a run that began before then, or any
	// when it is false, stays hidden.
	ReadsRuns(ctx context.Context, workflowID uuid.UUID, ids []uuid.UUID) (since time.Time, reads bool, err error)
}

// hide leaves the runs' data out for who does not manage the workflow,
// and for a manager who may not read what a run wrote into a data set, or
// what one that led to it did.
func (s *Service) hide(ctx context.Context, rs []Detail, manages bool) error {
	var of []workflows.Run
	if manages {
		for _, r := range rs {
			of = append(of, r.Run)
		}
	}
	reading, err := s.reading(ctx, of...)
	if err != nil {
		return err
	}
	for i, r := range rs {
		rs[i].Data = nil
		if !manages {
			continue
		}
		shown, err := reading.reads(ctx, r.Run)
		if err != nil {
			return err
		}
		if shown {
			rs[i].Data = r.ShownData()
		}
	}
	return nil
}

// reading tells whose data a reader gets, asking for each version of a
// workflow once, however many runs it had.
type reading struct {
	s        *Service
	starters map[uuid.UUID]workflows.Run
	versions map[version]readable
}

type version struct {
	workflowID uuid.UUID
	number     int
}

// readable is since when a version's runs may be read, if at all.
type readable struct {
	since time.Time
	reads bool
}

// reading reads what led to the runs of.
func (s *Service) reading(ctx context.Context, of ...workflows.Run) (*reading, error) {
	out := &reading{s: s, starters: map[uuid.UUID]workflows.Run{}, versions: map[version]readable{}}
	var ids []uuid.UUID
	for _, r := range of {
		ids = append(ids, r.Starters()...)
	}
	if s.DataSets == nil || len(ids) == 0 {
		return out, nil
	}
	slices.SortFunc(ids, uuid.UUID.Compare)
	starters, err := s.Store.RunHeads(ctx, slices.Compact(ids))
	for _, r := range starters {
		out.starters[r.ID] = r
	}
	return out, err
}

// reads reports whether the caller may read what r and every run that led
// to it wrote into data sets, for the text one hands on may hold it. Of
// one that is gone nobody knows any more who might.
func (g *reading) reads(ctx context.Context, r workflows.Run) (bool, error) {
	if g.s.DataSets == nil {
		return true, nil
	}
	if ok, err := g.readsOne(ctx, r); err != nil || !ok {
		return false, err
	}
	for _, id := range r.Starters() {
		starter, found := g.starters[id]
		if !found {
			return false, nil
		}
		if ok, err := g.readsOne(ctx, starter); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func (g *reading) readsOne(ctx context.Context, r workflows.Run) (bool, error) {
	v := version{r.WorkflowID, r.Version}
	got, known := g.versions[v]
	if !known {
		var err error
		if got, err = g.ask(ctx, v); err != nil {
			return false, err
		}
		g.versions[v] = got
	}
	return got.reads && !r.CreatedAt.Before(got.since), nil
}

// ask is since when the caller may read v's runs. Of a version that is
// gone nobody knows what it filled.
func (g *reading) ask(ctx context.Context, v version) (readable, error) {
	def, err := g.s.Store.VersionOf(ctx, v.workflowID, v.number)
	if errors.Is(err, workflows.ErrNotFound) {
		return readable{}, nil
	}
	if err != nil {
		return readable{}, err
	}
	var ids []uuid.UUID
	for _, d := range definition.Check(def).DataSets {
		ids = append(ids, d.ID)
	}
	if len(ids) == 0 {
		return readable{reads: true}, nil
	}
	var out readable
	out.since, out.reads, err = g.s.DataSets.ReadsRuns(ctx, v.workflowID, ids)
	return out, err
}
