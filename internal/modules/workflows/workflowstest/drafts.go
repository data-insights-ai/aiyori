// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflowstest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
)

// draftEvent is what the person hears of a change of their draft.
func draftEvent(d workflows.Workflow) workflows.Event {
	return workflows.Event{PersonID: d.OwnerID, WorkflowID: d.ID, Review: true}
}

func cloneDraft(d workflows.Workflow) workflows.Workflow {
	d.Definition = bytes.Clone(d.Definition)
	p := *d.Proposal
	p.Foreign = slices.Clone(p.Foreign)
	for i := range p.Foreign {
		p.Foreign[i].Paths = nil // the fields follow the definition
	}
	d.Proposal, d.Manageable = &p, false
	return d
}

func (s *Store) draft(person, id uuid.UUID) int {
	return slices.IndexFunc(s.drafts, func(d workflows.Workflow) bool { return d.OwnerID == person && d.ID == id })
}

// InsertDraft implements workflows.DraftStore.
func (s *Store) InsertDraft(_ context.Context, d workflows.Workflow, limit int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, o := range s.drafts {
		if o.OwnerID == d.OwnerID {
			n++
		}
	}
	if n >= limit {
		return fmt.Errorf("%w: %d drafts wait already", workflows.ErrConflict, limit)
	}
	s.drafts = append(s.drafts, cloneDraft(d))
	s.events = append(s.events, draftEvent(d))
	return nil
}

// DraftOf implements workflows.DraftStore.
func (s *Store) DraftOf(_ context.Context, person, id uuid.UUID) (workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.draft(person, id)
	if i < 0 {
		return workflows.Workflow{}, workflows.ErrNotFound
	}
	return cloneDraft(s.drafts[i]), nil
}

// DraftsOf implements workflows.DraftStore.
func (s *Store) DraftsOf(_ context.Context, person uuid.UUID) ([]workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []workflows.Workflow
	for _, d := range s.drafts {
		if d.OwnerID == person {
			out = append(out, cloneDraft(d))
		}
	}
	return out, nil
}

// UpdateDraft implements workflows.DraftStore.
func (s *Store) UpdateDraft(_ context.Context, d workflows.Workflow, read int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.draft(d.OwnerID, d.ID)
	if i < 0 || s.drafts[i].Version != read {
		return workflows.ErrStale
	}
	d.Version = read + 1
	s.drafts[i] = cloneDraft(d)
	s.events = append(s.events, draftEvent(d))
	return nil
}

// DeleteDraft implements workflows.DraftStore.
func (s *Store) DeleteDraft(_ context.Context, person, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.draft(person, id)
	if i < 0 {
		return workflows.ErrNotFound
	}
	s.events = append(s.events, draftEvent(s.drafts[i]))
	s.drafts = slices.Delete(s.drafts, i, i+1)
	return nil
}

// EnableDraft implements workflows.DraftStore.
func (s *Store) EnableDraft(ctx context.Context, w workflows.Workflow, read, limit int, ev workflows.Event) error {
	d, err := s.DraftOf(ctx, w.OwnerID, w.ID)
	if err != nil || d.Version != read {
		return workflows.ErrStale
	}
	if err := s.Insert(ctx, w, limit, ev); err != nil {
		return err
	}
	return s.DeleteDraft(ctx, w.OwnerID, w.ID)
}

// ExpireDrafts implements workflows.DraftStore.
func (s *Store) ExpireDrafts(_ context.Context, before time.Time, limit int) ([]workflows.Workflow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var gone []workflows.Workflow
	s.drafts = slices.DeleteFunc(s.drafts, func(d workflows.Workflow) bool {
		old := d.CreatedAt.Before(before) && len(gone) < limit
		if old {
			gone = append(gone, goneDraft(d))
			s.events = append(s.events, draftEvent(d))
		}
		return old
	})
	return gone, nil
}

// goneDraft is a deleted draft as the store returns it, by its ids, with
// an empty Proposal, which says that it was one.
func goneDraft(d workflows.Workflow) workflows.Workflow {
	return workflows.Workflow{ID: d.ID, Scope: d.Scope, ChannelID: d.ChannelID, OwnerID: d.OwnerID, Version: d.Version, Proposal: &workflows.Proposal{}}
}

// eraseDrafts deletes the drafts of person and takes them off those they
// proposed.
func (s *Store) eraseDrafts(person uuid.UUID) []workflows.Workflow {
	var gone []workflows.Workflow
	s.drafts = slices.DeleteFunc(s.drafts, func(d workflows.Workflow) bool {
		if d.OwnerID == person {
			gone = append(gone, goneDraft(d))
		}
		return d.OwnerID == person
	})
	for i := range s.drafts {
		if s.drafts[i].Proposal.By == person {
			s.drafts[i].Proposal.By = uuid.UUID{}
		}
	}
	return gone
}

func reviewOfDraft(d workflows.Workflow) workflows.Review {
	return workflows.Review{
		WorkflowID: d.ID, Name: d.Name, CreatedAt: d.CreatedAt, Draft: true, ProposedBy: d.Proposal.By, ChannelID: d.ChannelID,
	}
}

var foreignFound = foreign.Found{Value: "https://example.org/a", From: []foreign.Origin{{Kind: foreign.OriginToolResult}}}

// draftOf is a draft of person in channel, proposed by bot at at.
func draftOf(newWorkflow maker, channel, person, bot uuid.UUID, name string, at time.Time) workflows.Workflow {
	d := newWorkflow(channel, person, name)
	d.Enabled, d.CreatedAt, d.UpdatedAt = false, at, at
	d.Proposal = &workflows.Proposal{By: bot, At: at, Foreign: []workflows.ForeignInput{{Found: foreignFound}}}
	return d
}

// draftContract is what a workflows.DraftStore holds.
func draftContract(t *testing.T, open func(t *testing.T) workflows.Store, newWorkflow maker) {
	t.Run("a draft is its person's alone and no workflow", func(t *testing.T) { draftApart(t, open(t), newWorkflow) })
	t.Run("a person has a limited number of drafts", func(t *testing.T) { draftLimit(t, open(t), newWorkflow) })
	t.Run("a draft changes from the version read", func(t *testing.T) { draftVersions(t, open(t), newWorkflow) })
	t.Run("an enabled draft becomes a workflow, both or neither", func(t *testing.T) { draftEnabled(t, open(t), newWorkflow) })
	t.Run("a draft waits for its person's review", func(t *testing.T) { draftWaits(t, open(t), newWorkflow) })
	t.Run("old drafts expire, an erased person's go", func(t *testing.T) { draftGone(t, open(t), newWorkflow) })
}

var proposedAt = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)

func insertDraft(t *testing.T, s workflows.Store, d workflows.Workflow) {
	t.Helper()
	if err := s.InsertDraft(t.Context(), d, 10); err != nil {
		t.Fatal(err)
	}
}

func draftApart(t *testing.T, s workflows.Store, newWorkflow maker) {
	channel, person, bot := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	d := draftOf(newWorkflow, channel, person, bot, "Digest", proposedAt)
	insertDraft(t, s, d)
	got, err := s.DraftOf(t.Context(), person, d.ID)
	if err != nil || got.Name != "Digest" || got.Version != 1 || got.Enabled || len(got.Definition) == 0 {
		t.Fatalf("read back: %+v, %v", got, err)
	}
	checkProposal(t, got.Proposal, bot)
	notAnothers(t, s, d)
	if list, err := s.DraftsOf(t.Context(), person); err != nil || len(list) != 1 || list[0].ID != d.ID {
		t.Errorf("among the person's drafts: %+v, %v", list, err)
	}
}

func checkProposal(t *testing.T, p *workflows.Proposal, bot uuid.UUID) {
	t.Helper()
	if p == nil || p.By != bot || !p.At.Equal(proposedAt) || len(p.Foreign) != 1 || p.Foreign[0].Value != "https://example.org/a" ||
		len(p.Foreign[0].From) != 1 || p.Foreign[0].From[0].Kind != foreign.OriginToolResult {
		t.Errorf("its proposal: %+v", p)
	}
}

// notAnothers: nobody but its person finds d, nor does what reads workflows.
func notAnothers(t *testing.T, s workflows.Store, d workflows.Workflow) {
	t.Helper()
	if _, err := s.DraftOf(t.Context(), uuid.NewV7(), d.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("another person's: %v", err)
	}
	if err := s.DeleteDraft(t.Context(), uuid.NewV7(), d.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("deleted by another person: %v", err)
	}
	if _, err := s.Workflow(t.Context(), d.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("read as a workflow: %v", err)
	}
	if list, err := s.Workflows(t.Context(), d.ChannelID); err != nil || len(list) != 0 {
		t.Errorf("among the channel's workflows: %+v, %v", list, err)
	}
}

func draftLimit(t *testing.T, s workflows.Store, newWorkflow maker) {
	channel, person, bot := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	// Two drafts may have one name: only one of them can be enabled.
	for range 2 {
		if err := s.InsertDraft(t.Context(), draftOf(newWorkflow, channel, person, bot, "Digest", proposedAt), 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.InsertDraft(t.Context(), draftOf(newWorkflow, channel, person, bot, "More", proposedAt), 2); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("past the limit: %v", err)
	}
	if err := s.InsertDraft(t.Context(), draftOf(newWorkflow, channel, uuid.NewV7(), bot, "Theirs", proposedAt), 2); err != nil {
		t.Errorf("another person's first: %v", err)
	}
}

func draftVersions(t *testing.T, s workflows.Store, newWorkflow maker) {
	d := draftOf(newWorkflow, uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), "Digest", proposedAt)
	insertDraft(t, s, d)
	d.Name, d.Proposal.Foreign = "Evening digest", nil
	if err := s.UpdateDraft(t.Context(), d, 1); err != nil {
		t.Fatal(err)
	}
	got, err := s.DraftOf(t.Context(), d.OwnerID, d.ID)
	if err != nil || got.Name != "Evening digest" || got.Version != 2 || len(got.Proposal.Foreign) != 0 {
		t.Errorf("changed: %+v, %v", got, err)
	}
	if err := s.UpdateDraft(t.Context(), d, 1); !errors.Is(err, workflows.ErrStale) {
		t.Errorf("from a version replaced: %v", err)
	}
}

func draftEnabled(t *testing.T, s workflows.Store, newWorkflow maker) {
	channel, person, bot := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	d := draftOf(newWorkflow, channel, person, bot, "Digest", proposedAt)
	insertDraft(t, s, d)
	w := d
	w.Proposal, w.Enabled = nil, true
	ev := workflows.Event{ChannelID: channel, WorkflowID: w.ID}
	if err := s.EnableDraft(t.Context(), w, 2, 1, ev); !errors.Is(err, workflows.ErrStale) {
		t.Errorf("at another version: %v", err)
	}
	if err := s.EnableDraft(t.Context(), w, 1, 0, ev); !errors.Is(err, workflows.ErrConflict) {
		t.Errorf("in a full channel: %v", err)
	}
	if _, err := s.DraftOf(t.Context(), person, d.ID); err != nil {
		t.Fatalf("refused, the draft is gone: %v", err)
	}
	if err := s.EnableDraft(t.Context(), w, 1, 1, ev); err != nil {
		t.Fatal(err)
	}
	got, err := s.Workflow(t.Context(), w.ID)
	if err != nil || !got.Enabled || got.Version != 1 || got.OwnerID != person || got.Proposal != nil {
		t.Errorf("the workflow: %+v, %v", got, err)
	}
	if _, err := s.DraftOf(t.Context(), person, d.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("the draft stayed: %v", err)
	}
	if err := s.EnableDraft(t.Context(), w, 1, 5, ev); !errors.Is(err, workflows.ErrStale) {
		t.Errorf("enabled twice: %v", err)
	}
}

func draftWaits(t *testing.T, s workflows.Store, newWorkflow maker) {
	channel, person, bot := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	copies := copiedForReview(t, s, newWorkflow, person, proposedAt)
	d := draftOf(newWorkflow, channel, person, bot, "Standup", proposedAt.Add(30*time.Second))
	insertDraft(t, s, d)
	got, err := s.Reviewing(t.Context(), person, uuid.UUID{}, time.Time{}, uuid.UUID{}, 10)
	if err != nil || len(got) != 3 || got[0].WorkflowID != copies[0] || got[1].WorkflowID != d.ID || got[2].WorkflowID != copies[1] {
		t.Fatalf("by their creation: %+v, %v", got, err)
	}
	if r := got[1]; !r.Draft || r.ProposedBy != bot || r.ChannelID != channel || r.Name != "Standup" || got[0].Draft {
		t.Errorf("the draft: %+v", r)
	}
	draftWaitsWhere(t, s, d)
}

// draftWaitsWhere: d waits in its channel and alone, for its person only.
func draftWaitsWhere(t *testing.T, s workflows.Store, d workflows.Workflow) {
	t.Helper()
	if in, err := s.Reviewing(t.Context(), d.OwnerID, d.ChannelID, time.Time{}, uuid.UUID{}, 10); err != nil || len(in) != 1 || in[0].WorkflowID != d.ID {
		t.Errorf("in the channel: %+v, %v", in, err)
	}
	if one, err := s.ReviewingOne(t.Context(), d.OwnerID, d.ID); err != nil || !one.Draft {
		t.Errorf("alone: %+v, %v", one, err)
	}
	if _, err := s.ReviewingOne(t.Context(), d.Proposal.By, d.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("for its proposer: %v", err)
	}
}

func draftGone(t *testing.T, s workflows.Store, newWorkflow maker) {
	channel, person, bot, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	old := draftOf(newWorkflow, channel, person, bot, "Old", proposedAt)
	young := draftOf(newWorkflow, channel, person, bot, "Young", proposedAt.Add(time.Hour))
	theirs := draftOf(newWorkflow, channel, other, person, "Theirs", proposedAt.Add(time.Hour))
	for _, d := range []workflows.Workflow{old, young, theirs} {
		insertDraft(t, s, d)
	}
	gone, err := s.ExpireDrafts(t.Context(), proposedAt.Add(time.Minute), 10)
	if err != nil || len(gone) != 1 || gone[0].ID != old.ID || gone[0].OwnerID != person || gone[0].Name != "" {
		t.Errorf("expired: %+v, %v", gone, err)
	}
	_, deleted, err := s.ErasePerson(t.Context(), person, proposedAt, NoHolds)
	if err != nil || len(deleted) != 1 || deleted[0].ID != young.ID || deleted[0].Proposal == nil {
		t.Errorf("erased with the person: %+v, %v", deleted, err)
	}
	if left, err := s.DraftsOf(t.Context(), person); err != nil || len(left) != 0 {
		t.Errorf("after the erasure: %+v, %v", left, err)
	}
	if kept, err := s.DraftOf(t.Context(), other, theirs.ID); err != nil || kept.Proposal.By != (uuid.UUID{}) {
		t.Errorf("one the erased person proposed names them: %+v, %v", kept.Proposal, err)
	}
}
