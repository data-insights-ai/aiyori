// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package workflowstest holds in-memory fakes of the workflows module's
// ports, for its tests and the module list's (wire/wiretest).
package workflowstest

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// Store keeps workflows and their versions in memory and the events it
// would have written.
type Store struct {
	mu   sync.Mutex
	asks []askRow
	// copies are the workflows the upgrade copied; tombstones the deleted
	// ones whose source is not deleted yet.
	copies, tombstones map[uuid.UUID]bool
	// unconfirmed are the versions whose calls wait for a person.
	unconfirmed []workflows.Unconfirmed
	// Told are the people told what waits for them changed (SetAsked,
	// MoveRun's Unconfirmed, Confirm).
	Told      []uuid.UUID
	workflows []workflows.Workflow
	versions  map[uuid.UUID][]workflows.Version
	events    []workflows.Event
	runs      []workflows.Run
	steps     map[uuid.UUID][]workflows.StepRun
	schedules map[uuid.UUID]schedule
	enqueued  []uuid.UUID
	runEvents []workflows.RunEvent
	retired   []Retirement
	// enabledAt is when a workflow was last enabled again.
	enabledAt map[uuid.UUID]time.Time
	places    map[uuid.UUID][]uuid.UUID
	// inPlace is InPlace's lock, one for every place: stricter than the
	// database's per place, as a fake may be.
	inPlace sync.Mutex
	// placeLocks counts InPlace's calls.
	placeLocks int
	// policy is the stored policy; nil while the defaults hold.
	policy *workflows.Policy
	// channelLimits are the channels' own limits.
	channelLimits map[uuid.UUID]workflows.ChannelLimits
	// pauses are workspace workflows' pauses by workflow and channel.
	pauses map[[2]uuid.UUID]workflows.ChannelPause
	// resumedAt is when a workspace workflow was last resumed in one
	// channel, by workflow and channel.
	resumedAt map[[2]uuid.UUID]time.Time
	// confirmations are who confirmed which version's calls.
	confirmations []confirmation
	// enablers are who last wrote or enabled each version.
	enablers []confirmation
	// deleted are the workflows deleted while a legal hold kept some of
	// their runs, which no reader sees, until PurgeDeleted.
	deleted map[uuid.UUID]workflows.Workflow
	// Audit, when set, records what a move's event audits, as the
	// database store records it in the move's transaction.
	Audit workflows.Audit
}

var _ workflows.Store = (*Store)(nil)

// InTx implements workflows.Store: a failed fn leaves the workflows as
// they were.
func (s *Store) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	s.mu.Lock()
	kept, versions, events, enablers := slices.Clone(s.workflows), maps.Clone(s.versions), slices.Clone(s.events), slices.Clone(s.enablers)
	s.mu.Unlock()
	err := fn(ctx)
	if err != nil {
		s.mu.Lock()
		s.workflows, s.versions, s.events, s.enablers = kept, versions, events, enablers
		s.mu.Unlock()
	}
	return err
}

// Workflows implements workflows.Store.
func (s *Store) Workflows(_ context.Context, channelID uuid.UUID) ([]workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Workflow
	for _, w := range s.workflows {
		if w.ChannelID == channelID {
			out = append(out, clone(w))
		}
	}
	return out, nil
}

// All implements workflows.Store.
func (s *Store) All(_ context.Context, after uuid.UUID, limit int) ([]workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sorted := slices.SortedFunc(slices.Values(s.workflows), func(a, b workflows.Workflow) int { return a.ID.Compare(b.ID) })
	var out []workflows.Workflow
	for _, w := range sorted {
		if w.ID.Compare(after) > 0 && len(out) < limit && !w.Personal() {
			out = append(out, clone(w))
		}
	}
	return out, nil
}

// Workflow implements workflows.Store.
func (s *Store) Workflow(_ context.Context, id uuid.UUID) (workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return workflows.Workflow{}, workflows.ErrNotFound
	}
	return clone(s.workflows[i]), nil
}

// Insert implements workflows.Store.
func (s *Store) Insert(_ context.Context, w workflows.Workflow, limit int, ev workflows.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, o := range s.workflows {
		if holder(o) == holder(w) {
			count++
			if o.Name == w.Name {
				return workflows.ErrNameTaken
			}
		}
	}
	if count >= limit {
		return fmt.Errorf("%w: the channel holds %d workflows", workflows.ErrConflict, limit)
	}
	w.Manageable = false
	s.workflows = append(s.workflows, clone(w))
	if s.versions == nil {
		s.versions = map[uuid.UUID][]workflows.Version{}
	}
	s.versions[w.ID] = []workflows.Version{{
		Number: 1, Definition: bytes.Clone(w.Definition), CreatedBy: cmp.Or(w.WrittenBy, w.OwnerID), CreatedAt: w.CreatedAt,
	}}
	s.setEnabler(w.ID, 1, cmp.Or(w.WrittenBy, w.OwnerID))
	s.events = append(s.events, ev)
	return nil
}

// holder is whose workflows w counts among, as postgres' channel_id
// holds it: its channel, or a person's own workflow's person.
func holder(w workflows.Workflow) uuid.UUID {
	if w.Personal() {
		return w.OwnerID
	}
	return w.ChannelID
}

// changedSince reports whether at differs from read in a field a change
// writes, as postgres' WorkflowForUpdate compares them.
func changedSince(at, read workflows.Workflow) bool {
	return at.Version != read.Version || at.Enabled != read.Enabled || at.OwnerID != read.OwnerID || at.Name != read.Name ||
		at.Autonomy != read.Autonomy
}

// Update implements workflows.Store.
func (s *Store) Update(_ context.Context, w, read workflows.Workflow, newVersion bool, by uuid.UUID, ev workflows.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(w.ID)
	if i < 0 {
		return workflows.ErrNotFound
	}
	if changedSince(s.workflows[i], read) {
		return workflows.ErrStale
	}
	for _, o := range s.workflows {
		if o.ID != w.ID && o.ChannelID == w.ChannelID && o.Name == w.Name {
			return workflows.ErrNameTaken
		}
	}
	// The account is the steps' to set and clear, and the channel and
	// label stay, as in postgres: a workspace workflow the engine pauses
	// comes as it ran in one channel.
	w.Manageable, w.AccountID = false, s.workflows[i].AccountID
	w.ChannelID, w.LabelID = s.workflows[i].ChannelID, s.workflows[i].LabelID
	// A new version ends a copy's own limits, as in postgres.
	w.CopyLimits = s.workflows[i].CopyLimits && !newVersion
	if w.Enabled && !s.workflows[i].Enabled {
		if s.enabledAt == nil {
			s.enabledAt = map[uuid.UUID]time.Time{}
		}
		s.enabledAt[w.ID] = w.UpdatedAt
	}
	s.workflows[i] = clone(w)
	if newVersion {
		s.versions[w.ID] = append(s.versions[w.ID], workflows.Version{
			Number: w.Version, Definition: bytes.Clone(w.Definition), CreatedBy: by, CreatedAt: w.UpdatedAt,
		})
		s.supersede(w)
	}
	if ev.Enables {
		s.setEnabler(w.ID, w.Version, by)
	}
	s.events = append(s.events, ev)
	if w.OwnerID != read.OwnerID {
		s.endOtherVersions(w)
	}
	return nil
}

// endOtherVersions fails the open runs of w's other versions and starts
// a queued one for each place among the runs at once that came free.
func (s *Store) endOtherVersions(w workflows.Workflow) {
	var freed []uuid.UUID
	for i, r := range s.runs {
		if r.WorkflowID != w.ID || r.Version == w.Version || r.State.Ended() {
			continue
		}
		if holdsPlace(r.State) {
			freed = append(freed, r.ChannelID)
		}
		r.State, r.Error, r.WaitUntil, r.UpdatedAt, r.EndedAt = workflows.RunFailed, workflows.ErrorOwnerChanged, time.Time{}, w.UpdatedAt, w.UpdatedAt
		s.runs[i] = r
		s.runEvents = append(s.runEvents, workflows.RunEventOf(r))
	}
	for _, channelID := range freed {
		s.startQueued(w.ID, channelID, w.UpdatedAt)
	}
}

// Delete implements workflows.Store.
func (s *Store) Delete(ctx context.Context, id uuid.UUID, held workflows.Holds, ev workflows.Event) error {
	h, err := holdsOf(ctx, held)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return workflows.ErrNotFound
	}
	if account := s.workflows[i].AccountID; account != (uuid.UUID{}) {
		s.retired = append(s.retired, Retirement{AccountID: account, WorkflowID: id})
	}
	s.remove(i, h)
	s.events = append(s.events, ev)
	return nil
}

// Retired are the accounts whose retirement the store would have
// enqueued, and forgets them: a test works them as River would.
func (s *Store) Retired() []Retirement {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.retired
	s.retired = nil
	return out
}

// Versions implements workflows.Store.
func (s *Store) Versions(_ context.Context, id uuid.UUID, before, limit int) ([]workflows.Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Version
	for _, v := range slices.Backward(s.versions[id]) {
		if (before == 0 || v.Number < before) && len(out) < limit {
			v.Definition = bytes.Clone(v.Definition)
			out = append(out, v)
		}
	}
	return out, nil
}

// OwnedBy implements workflows.Store.
func (s *Store) OwnedBy(_ context.Context, userID uuid.UUID) ([]workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Workflow
	for _, w := range s.workflows {
		if w.OwnerID == userID {
			out = append(out, clone(w))
		}
	}
	return out, nil
}

// PersonWorkflows implements workflows.Store.
func (s *Store) PersonWorkflows(_ context.Context, userID uuid.UUID) ([]workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Workflow
	for _, w := range s.workflows {
		if w.Personal() && w.OwnerID == userID {
			out = append(out, clone(w))
		}
	}
	return out, nil
}

// VersionsBy implements workflows.Store.
func (s *Store) VersionsBy(_ context.Context, userID uuid.UUID) ([]workflows.WrittenVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.WrittenVersion
	for _, w := range s.workflows {
		for _, v := range s.versions[w.ID] {
			if v.CreatedBy == userID {
				out = append(out, workflows.WrittenVersion{WorkflowID: w.ID, Number: v.Number, CreatedAt: v.CreatedAt})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b workflows.WrittenVersion) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

// ErasePerson implements workflows.Store.
func (s *Store) ErasePerson(ctx context.Context, userID uuid.UUID, at time.Time, held workflows.Holds) (paused, deleted []workflows.Workflow, err error) {
	h, err := holdsOf(ctx, held)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	deleted = s.deleteOwn(userID, h)
	s.asks = slices.DeleteFunc(s.asks, func(row askRow) bool { return row.person == userID })
	s.unconfirm(func(c confirmation) bool { return c.by == userID })
	s.unnameLimits(userID)
	s.unnameRuns(userID, at, h)
	for i, w := range s.workflows {
		if w.OwnerID != userID {
			continue
		}
		was := w.Enabled
		w.OwnerID, w.Enabled, w.UpdatedAt = uuid.UUID{}, false, at
		if was {
			w.PausedReason = workflows.ErrorOwnerLost
		}
		s.workflows[i] = w
		s.events = append(s.events, workflows.Event{ChannelID: w.ChannelID, WorkflowID: w.ID, Commands: workflows.HasCommand(w)})
		if was {
			paused = append(paused, clone(w))
		}
	}
	for id, vs := range s.versions {
		for i := range vs {
			if vs[i].CreatedBy == userID {
				s.versions[id][i].CreatedBy = uuid.UUID{}
			}
		}
	}
	return paused, deleted, nil
}

// Events are the events the store would have written, in order.
func (s *Store) Events() []workflows.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

func (s *Store) index(id uuid.UUID) int {
	return slices.IndexFunc(s.workflows, func(w workflows.Workflow) bool { return w.ID == id })
}

func clone(w workflows.Workflow) workflows.Workflow {
	w.Definition = bytes.Clone(w.Definition)
	return workflows.Stored(w)
}

// Notices are the notices the store would have written with its events,
// once per request id, as notify delivers them.
func (s *Store) Notices() []notify.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []notify.Request
	for _, ev := range s.events {
		all = append(all, ev.Notices...)
	}
	for _, ev := range s.runEvents {
		all = append(all, ev.Notices...)
	}
	var out []notify.Request
	for _, n := range all {
		if !slices.ContainsFunc(out, func(o notify.Request) bool { return o.ID == n.ID }) {
			out = append(out, n)
		}
	}
	return out
}

// deleteOwn deletes a person's own workflows with their versions and
// the runs no hold in h keeps, under s.mu, and returns them.
func (s *Store) deleteOwn(userID uuid.UUID, h records.HeldScope) []workflows.Workflow {
	var out []workflows.Workflow
	for i, w := range slices.Backward(s.workflows) {
		if w.Personal() && w.OwnerID == userID {
			out = append(out, clone(s.remove(i, h)))
		}
	}
	slices.Reverse(out)
	return out
}
