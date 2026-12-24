// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package history is a workflow's runs as they are read and kept: who
// reads which of them and what of each, and how long their data stays.
package history

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// Definitions are the workflows the runs belong to, as the caller reads
// them; the module's workflows.Service answers it.
type Definitions interface {
	// Access returns a workflow the caller reads and whether they manage it.
	Access(ctx context.Context, id uuid.UUID) (workflows.Workflow, identity.Principal, bool, error)
	// AccessRuns is Access for the runs a workflow has in a channel, for
	// whoever reads that channel, whether or not the workflow's label is
	// still on it.
	AccessRuns(ctx context.Context, id, channelID uuid.UUID) (workflows.Workflow, identity.Principal, bool, error)
	// Effective is the workspace's policy as it applies, checking no caller.
	Effective(ctx context.Context) (workflows.Policy, error)
}

// Chat reads a channel for the caller; chat's service is one.
type Chat interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
}

// Costs tells what the agent steps of workflow runs cost, each run's
// summed, in US dollars; the assistant module answers it, which keeps
// its runs' usage.
type Costs interface {
	WorkflowRunCosts(ctx context.Context, runIDs []uuid.UUID) (map[uuid.UUID]float64, error)
}

// DataSets are what a run may have filled; the datasets module answers it.
type DataSets interface {
	// ReadsRun reports whether the caller may read what a workflow's run
	// that began at began wrote into the data sets ids.
	ReadsRun(ctx context.Context, workflowID uuid.UUID, ids []uuid.UUID, began time.Time) (bool, error)
}

// Service reads runs.
type Service struct {
	Store       workflows.Store
	Definitions Definitions
	Chat        Chat
	// Held reads the legal holds, which keep run data past its retention;
	// without it no data expires.
	Held workflows.Holds
	// DataSets says who reads what a run wrote into a data set; without it
	// a workflow fills none.
	DataSets DataSets
	// Costs tells what agent steps cost; without it (no assistant module)
	// a run costs nothing.
	Costs Costs
}

// Detail is a run with its steps, as the caller may see it.
type Detail struct {
	workflows.Run
	Steps []workflows.StepRun
	// CostUSD is what its agent steps cost, for the workflow's
	// managers as its data; nil for anyone else.
	CostUSD *float64
}

// List returns up to limit runs of a workflow the caller reads, below
// before, the newest first; their data only to its managers. A key
// limited to channels gets only the runs whose own version stays within
// them, as Get does. next is the cursor of the page after, counted on
// the runs read, so one left out does not end the list early; zero when
// there is none.
func (s *Service) List(ctx context.Context, workflowID, before uuid.UUID, limit int) (out []Detail, next uuid.UUID, err error) {
	return s.ListIn(ctx, workflowID, uuid.UUID{}, before, limit)
}

// ListIn is List of the runs in one channel (zero: in every channel): a
// workspace workflow's runs in a channel, whether or not its label is
// still on it, for whoever reads that channel, with their data for the
// admins. Its runs in every channel are the admins'.
func (s *Service) ListIn(ctx context.Context, workflowID, channelID, before uuid.UUID, limit int) (out []Detail, next uuid.UUID, err error) {
	access := s.Definitions.Access
	if channelID != (uuid.UUID{}) {
		access = func(ctx context.Context, id uuid.UUID) (workflows.Workflow, identity.Principal, bool, error) {
			return s.Definitions.AccessRuns(ctx, id, channelID)
		}
	}
	w, p, manages, err := access(ctx, workflowID)
	if err != nil {
		return nil, uuid.UUID{}, err
	}
	if !w.Workspace() {
		channelID = uuid.UUID{} // a channel's workflow runs in its own
	}
	rs, err := s.Store.Runs(ctx, workflowID, channelID, before, limit)
	if err != nil {
		return nil, uuid.UUID{}, err
	}
	if n := len(rs); n > 0 && n == limit {
		next = rs[n-1].ID
	}
	// An admin's list of a workspace workflow's runs in every channel
	// keeps chat's privacy: none of a channel they do not read.
	kept, err := s.shownRuns(ctx, p, w, rs, w.Workspace() && channelID == (uuid.UUID{}))
	if err != nil {
		return nil, uuid.UUID{}, err
	}
	out, err = s.detailsOf(ctx, kept, manages)
	return out, next, err
}

// shownRuns are the runs of w that p sees: those whose version stays
// within a key's channels and, when byChannel, those of a channel p
// reads; each version and channel asked once.
func (s *Service) shownRuns(
	ctx context.Context, p identity.Principal, w workflows.Workflow, rs []workflows.Run, byChannel bool,
) ([]workflows.Run, error) {
	readable := map[uuid.UUID]bool{}
	reached := map[int]bool{w.Version: true}
	kept := make([]workflows.Run, 0, len(rs))
	for _, r := range rs {
		if byChannel {
			ok, err := s.reads(ctx, readable, r.ChannelID)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		ok, known := reached[r.Version]
		if !known {
			var err error
			if ok, err = s.reachesVersion(ctx, p, w, r.Version); err != nil {
				return nil, err
			}
			reached[r.Version] = ok
		}
		if ok {
			kept = append(kept, r)
		}
	}
	return kept, nil
}

// reads reports whether the caller reads a channel, each channel asked
// once.
func (s *Service) reads(ctx context.Context, seen map[uuid.UUID]bool, channelID uuid.UUID) (bool, error) {
	if ok, known := seen[channelID]; known {
		return ok, nil
	}
	_, err := s.Chat.Channel(ctx, channelID)
	if err != nil && !chat.Unreadable(err) {
		return false, err
	}
	seen[channelID] = err == nil
	return err == nil, nil
}

// Get returns a run of a workflow the caller reads; its data only to the
// workflow's managers.
func (s *Service) Get(ctx context.Context, runID uuid.UUID) (Detail, error) {
	r, manages, err := s.Readable(ctx, runID)
	if err != nil {
		return Detail{}, err
	}
	return s.Shown(ctx, r, manages)
}

// Shown is a run as its reader sees it, with its data only for a manager.
func (s *Service) Shown(ctx context.Context, r workflows.Run, manages bool) (Detail, error) {
	ds, err := s.detailsOf(ctx, []workflows.Run{r}, manages)
	if err != nil {
		return Detail{}, err
	}
	return ds[0], nil
}

// detailsOf are runs with their steps; their data and what their assistant
// steps cost, asked once for all of them, only for a manager.
func (s *Service) detailsOf(ctx context.Context, rs []workflows.Run, manages bool) ([]Detail, error) {
	out := make([]Detail, len(rs))
	ids := make([]uuid.UUID, len(rs))
	for i, r := range rs {
		steps, err := s.Store.RunSteps(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		out[i], ids[i] = Detail{Run: r, Steps: steps}, r.ID
	}
	if err := s.hide(ctx, out, manages); err != nil {
		return nil, err
	}
	if !manages || len(rs) == 0 {
		return out, nil
	}
	costs := map[uuid.UUID]float64{}
	if s.Costs != nil {
		var err error
		if costs, err = s.Costs.WorkflowRunCosts(ctx, ids); err != nil {
			return nil, err
		}
	}
	for i := range out {
		out[i].CostUSD = new(costs[out[i].ID])
	}
	return out, nil
}

// Readable is a run of a workflow the caller reads, and whether they
// manage it. A key limited to channels must reach every place of the
// version the run started with, not only of the workflow's current one:
// an older version may have named a place outside its channels.
func (s *Service) Readable(ctx context.Context, runID uuid.UUID) (workflows.Run, bool, error) {
	r, err := s.Store.Run(ctx, runID)
	if err != nil {
		return workflows.Run{}, false, err
	}
	// By the run's own channel: a run whose channel lost the label
	// finishes, and its people and the admins still reach it.
	w, p, manages, err := s.Definitions.AccessRuns(ctx, r.WorkflowID, r.ChannelID)
	if err != nil || r.Version == w.Version {
		return r, manages, err
	}
	ok, err := s.reachesVersion(ctx, p, w, r.Version)
	if err != nil {
		return workflows.Run{}, false, err
	}
	if !ok {
		return workflows.Run{}, false, workflows.ErrNotFound
	}
	return r, manages, nil
}

// reachesVersion reports whether the caller reaches every place of one
// version of w; a version that is gone reaches only an unlimited caller.
func (s *Service) reachesVersion(ctx context.Context, p identity.Principal, w workflows.Workflow, version int) (bool, error) {
	if !p.Limited() {
		return true, nil
	}
	def, err := s.Store.VersionOf(ctx, w.ID, version)
	if err != nil && !errors.Is(err, workflows.ErrNotFound) {
		return false, err
	}
	w.Definition = def
	return workflows.Reaches(p, w), nil
}

// expireBatch is how many runs one transaction empties, so the sweep
// holds no lock long.
const expireBatch = 500

// Retain empties the data of runs that ended before their channel's
// retention, for the compliance sweep (docs/explanation/workflows.md, "Retention"): a run's
// data follows the shortest of the retention of the channel it belongs
// to, the policy's period for workflows and the channel owners' period
// for them; its state, times and steps stay, and a legal hold keeps its
// data. Each expiry is worked a batch at a time until none is left.
func (s *Service) Retain(ctx context.Context, r module.Retention) (module.Removed, error) {
	out := module.Removed{}
	pol, err := s.Definitions.Effective(ctx)
	if err != nil {
		return out, err
	}
	own, err := s.Store.ChannelRetentions(ctx)
	if err != nil {
		return out, err
	}
	// Every period empties what ended before it, so together the
	// shortest one holds for each run.
	expiries := slices.Clone(r.Expiries)
	if before := pol.RetainedBefore(r.Now); !before.IsZero() {
		expiries = append(expiries, records.Expiry{Before: before})
	}
	for _, channelID := range slices.SortedFunc(maps.Keys(own), func(a, b uuid.UUID) int { return a.Compare(b) }) {
		expiries = append(expiries, records.Expiry{Channel: channelID, Before: r.Now.AddDate(0, 0, -own[channelID])})
	}
	if s.Held == nil {
		return out, workflows.ErrNoHolds
	}
	// The workflows deleted while a hold kept some of their runs go once
	// no hold keeps any (docs/explanation/legal-holds.md).
	for after := (uuid.UUID{}); ; {
		n, next, err := s.Store.PurgeDeleted(ctx, s.Held, after, expireBatch)
		out["deletedWorkflows"] += n
		if err != nil {
			return out, err
		}
		if next == (uuid.UUID{}) {
			break
		}
		after = next
	}
	for _, e := range expiries {
		for {
			n, err := s.Store.ExpireRunData(ctx, e, s.Held, expireBatch)
			out["workflowRunData"] += n
			if err != nil {
				return out, err
			}
			if n < expireBatch {
				break
			}
		}
	}
	return out, nil
}

// hide leaves the runs' data out for who does not manage the workflow,
// and for a manager who may not read what a run wrote into a data set.
func (s *Service) hide(ctx context.Context, rs []Detail, manages bool) error {
	filled := map[int][]uuid.UUID{}
	for i, r := range rs {
		shown := manages
		if manages && s.DataSets != nil {
			var err error
			if shown, err = s.readsRun(ctx, r.Run, filled); err != nil {
				return err
			}
		}
		rs[i].Data = nil
		if shown {
			rs[i].Data = r.ShownData()
		}
	}
	return nil
}

// readsRun reports whether the caller may read what r wrote into data
// sets; filled keeps which the workflow's versions fill.
func (s *Service) readsRun(ctx context.Context, r workflows.Run, filled map[int][]uuid.UUID) (bool, error) {
	ids, known := filled[r.Version]
	if !known {
		def, err := s.Store.VersionOf(ctx, r.WorkflowID, r.Version)
		if err != nil && !errors.Is(err, workflows.ErrNotFound) {
			return false, err
		}
		if err == nil {
			for _, d := range definition.Check(def).DataSets {
				ids = append(ids, d.ID)
			}
		}
		filled[r.Version] = ids
	}
	return s.DataSets.ReadsRun(ctx, r.WorkflowID, ids, r.CreatedAt)
}
