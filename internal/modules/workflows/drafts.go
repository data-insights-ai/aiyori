// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

// Drafts: a workflow somebody proposed to a person (docs/explanation/
// workflows.md, "Proposed by an assistant"). It runs nothing, calls
// nothing and is seen by nobody else until the person enables it, which
// creates the workflow as their own act: checked, limited and confirmed
// as one they wrote themselves. The store keeps drafts apart from the
// workflows, so what starts, lists, counts or answers for a workflow
// never meets one; only the operations of this file reach them.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat/foreign"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

const (
	// MaxDrafts is how many drafts wait for one person; the next is
	// refused until they enable or delete one.
	MaxDrafts = 20
	// DraftDays is how long a draft waits before it is deleted, whether or
	// not its person can still sign in.
	DraftDays = 30
	// expireAtOnce is how many drafts one round deletes.
	expireAtOnce = 500
)

// Proposal is what a draft says beside the workflow it would be.
type Proposal struct {
	// By is the assistant that proposed it, or the person themselves with
	// their own API key; zero once it was erased.
	By uuid.UUID
	At time.Time
	// Foreign are the URLs and mentions of the draft that the person did
	// not write, with where the assistant read them.
	Foreign []ForeignInput
}

// ExpiresAt is when the draft is deleted unless it was enabled.
func (p Proposal) ExpiresAt() time.Time { return p.At.AddDate(0, 0, DraftDays) }

// ForeignInput is a URL or a mention's token of a draft that its person
// did not write, and the fields that hold it, as JSON pointers into the
// workflow (/name, /definition/steps/0/url).
type ForeignInput struct {
	foreign.Found
	Paths []string
}

// Proposed is who proposes a draft and what they had read.
type Proposed struct {
	// By is the assistant; zero for the caller themselves.
	By uuid.UUID
	// RunID is the assistant's run, for the audit log.
	RunID uuid.UUID
	// ChannelID is the conversation the run answers in, whose messages
	// alone a foreign value names.
	ChannelID uuid.UUID
	// Material is what the run read and was given.
	Material []foreign.Material
}

// DraftStore keeps the drafts, apart from the workflows. Each belongs to
// one person (Workflow.OwnerID), and every lookup names that person.
type DraftStore interface {
	// InsertDraft stores d; ErrConflict when its person has limit drafts
	// already, counted with the insert.
	InsertDraft(ctx context.Context, d Workflow, limit int) error
	DraftOf(ctx context.Context, person, id uuid.UUID) (Workflow, error)
	// DraftsOf lists person's drafts, oldest first.
	DraftsOf(ctx context.Context, person uuid.UUID) ([]Workflow, error)
	// UpdateDraft stores d over its version read, one version on;
	// ErrStale when it is at another.
	UpdateDraft(ctx context.Context, d Workflow, read int) error
	DeleteDraft(ctx context.Context, person, id uuid.UUID) error
	// EnableDraft stores w as Insert does and removes the draft of its id
	// at version read, both or neither; ErrStale when the draft changed or
	// went.
	EnableDraft(ctx context.Context, w Workflow, read, limit int, ev Event) error
	// ExpireDrafts deletes up to limit drafts made before before and
	// returns them, without their texts.
	ExpireDrafts(ctx context.Context, before time.Time, limit int) ([]Workflow, error)
}

// Propose stores r as a draft for the caller, a person who may create it:
// checked in full as Create checks it, never enabled whatever r says, and
// with none of its calls confirmed.
func (s *Service) Propose(ctx context.Context, r Request, by Proposed) (Workflow, error) {
	if r.Scope == ScopeWorkspace {
		return Workflow{}, fmt.Errorf("%w: scope: a workspace workflow has no draft", ErrInvalidInput)
	}
	p, err := s.person(ctx)
	if err != nil {
		return Workflow{}, err
	}
	if _, err := s.checkedDraft(ctx, r); err != nil {
		return Workflow{}, err
	}
	now := s.p.Now()
	d := Workflow{
		ID: uuid.NewV7(), Scope: r.Scope, ChannelID: r.ChannelID, OwnerID: p.UserID, Name: strings.TrimSpace(r.Name),
		Version: 1, Definition: r.Definition, Autonomy: identity.AutonomyAct, CreatedAt: now, UpdatedAt: now, Manageable: true,
	}
	found, err := s.foreignIn(ctx, p, d, by)
	if err != nil {
		return Workflow{}, err
	}
	proposer := by.By
	if proposer == (uuid.UUID{}) {
		proposer = p.UserID
	}
	d.Proposal = &Proposal{By: proposer, At: now, Foreign: found}
	if err := s.p.Store.InsertDraft(ctx, d, MaxDrafts); err != nil {
		return Workflow{}, err
	}
	details := map[string]string{"draft": "true", "proposedBy": proposer.String()}
	if by.RunID != (uuid.UUID{}) {
		details[audit.Run] = by.RunID.String()
	}
	s.record(ctx, p, audit.WorkflowCreated, d, details)
	return shownDraft(d), nil
}

// checkedDraft is the policy r is created under, once the caller may
// create it and nothing is wrong with it; *Invalid names every problem.
func (s *Service) checkedDraft(ctx context.Context, r Request) (Policy, error) {
	_, pol, err := s.creator(ctx, r)
	if err != nil {
		return Policy{}, err
	}
	v, err := s.Validate(ctx, r)
	if err != nil {
		return Policy{}, err
	}
	if v = storable(v); len(v.Problems) > 0 {
		return Policy{}, &Invalid{Problems: v.Problems}
	}
	return pol, nil
}

// foreignIn are the URLs and mentions of d that p did not write. An
// assistant's draft trusts what p wrote in the messages its run read,
// read again as p. With an API key nobody vouches for any of them; in a
// browser session p wrote them all.
func (s *Service) foreignIn(ctx context.Context, p identity.Principal, d Workflow, by Proposed) ([]ForeignInput, error) {
	if by.By == (uuid.UUID{}) && !p.ViaKey() {
		return nil, nil
	}
	values := valuesOf(d)
	if len(values) == 0 {
		return nil, nil
	}
	var material []foreign.Material
	if len(by.Material) > 0 && s.p.Messages != nil {
		var err error
		if material, err = (foreign.Judge{Chat: s.p.Messages}).Resolved(ctx, by.ChannelID, by.Material); err != nil {
			return nil, err
		}
	}
	found := foreign.FindValues(values, material, func(m foreign.Material) bool { return m.Author == p.UserID })
	// FindValues stops at MaxFound; what it left out would stand unmarked.
	if len(found) == foreign.MaxFound {
		return nil, errForeign
	}
	out := make([]ForeignInput, len(found))
	for i, f := range found {
		out[i] = ForeignInput{Found: f}
	}
	return out, nil
}

var errForeign = fmt.Errorf("%w: definition: fewer than %d URLs and mentions the person did not write", ErrInvalidInput, foreign.MaxFound)

// text is a string of a draft and the field that holds it.
type text struct{ path, text string }

// textsOf are d's name, the strings of its definition, and the people it
// names as their mentions.
func textsOf(d Workflow) []text {
	out := []text{{"/name", d.Name}}
	for _, t := range definition.TextsOf(d.Definition) {
		out = append(out, text{"/definition" + t.Path, t.Text})
	}
	for _, p := range definition.Check(d.Definition).People {
		out = append(out, text{"/definition" + p.Path, foreign.MentionOf(p.ID)})
	}
	return out
}

// valuesOf are the distinct URLs and mentions of d.
func valuesOf(d Workflow) []string {
	var out []string
	for _, t := range textsOf(d) {
		for _, v := range foreign.Values(t.text) {
			if !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out
}

// shownDraft is d as its person reads it: each foreign value with the
// fields that hold it now, without those a change took out.
func shownDraft(d Workflow) Workflow {
	d.Manageable = true
	if d.Proposal == nil || len(d.Proposal.Foreign) == 0 {
		return d
	}
	at := map[string][]string{}
	for _, t := range textsOf(d) {
		for _, v := range foreign.Values(t.text) {
			at[v] = append(at[v], t.path)
		}
	}
	p := *d.Proposal
	p.Foreign = nil
	for _, f := range d.Proposal.Foreign {
		if f.Paths = at[f.Value]; len(f.Paths) > 0 {
			p.Foreign = append(p.Foreign, f)
		}
	}
	d.Proposal = &p
	return d
}

// readDraft is the caller's own draft id, with the caller; ErrNotFound for
// anyone else's, whoever asks, and for a key that does not reach all its
// places.
func (s *Service) readDraft(ctx context.Context, id uuid.UUID) (Workflow, identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Workflow{}, p, err
	}
	d, err := s.p.Store.DraftOf(ctx, p.UserID, id)
	if err == nil && !reaches(p, d) {
		err = ErrNotFound
	}
	if err != nil {
		return Workflow{}, p, err
	}
	return shownDraft(d), p, nil
}

// orDraft is the caller's draft id when no workflow of that id was found,
// else err as it is.
func (s *Service) orDraft(ctx context.Context, id uuid.UUID, err error) (Workflow, identity.Principal, error) {
	if !errors.Is(err, ErrNotFound) {
		return Workflow{}, identity.Principal{}, err
	}
	return s.readDraft(ctx, id)
}

// drafts are p's drafts of a channel, or with none their drafts of a
// workflow of their own, as p's lists show them behind the workflows.
func (s *Service) drafts(ctx context.Context, p identity.Principal, channelID uuid.UUID) ([]Workflow, error) {
	all, err := s.p.Store.DraftsOf(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	var out []Workflow
	for _, d := range all {
		if d.ChannelID == channelID && reaches(p, d) {
			out = append(out, shownDraft(d))
		}
	}
	return out, nil
}

// updateDraft changes or enables the caller's draft id when no workflow of
// that id was found (err).
func (s *Service) updateDraft(ctx context.Context, id uuid.UUID, ch Change, err error) (Workflow, error) {
	d, p, err := s.orDraft(ctx, id, err)
	if err != nil {
		return Workflow{}, err
	}
	return s.changeDraft(ctx, p, d, ch)
}

func (s *Service) changeDraft(ctx context.Context, p identity.Principal, d Workflow, ch Change) (Workflow, error) {
	if ch.Version != d.Version {
		return Workflow{}, fmt.Errorf("%w: it is at version %d", ErrStale, d.Version)
	}
	next := d
	if ch.Name != nil {
		next.Name = strings.TrimSpace(*ch.Name)
	}
	if ch.Definition != nil {
		next.Definition = ch.Definition
	}
	if a := ch.Autonomy; a != nil {
		if !a.Valid() {
			return Workflow{}, &Invalid{Problems: []Problem{problem("/autonomy", definition.CodeAutonomy, nil)}}
		}
		next.Autonomy = *a
	}
	pol, err := s.checkedDraft(ctx, Request{Scope: next.Scope, ChannelID: next.ChannelID, Name: next.Name, Definition: next.Definition, WorkflowID: d.ID})
	if err != nil {
		return Workflow{}, err
	}
	next.UpdatedAt = s.p.Now()
	if ch.Enabled != nil && *ch.Enabled {
		return s.enableDraft(ctx, p, next, pol)
	}
	// What a key puts in is foreign as what an assistant did; a value the
	// draft had keeps where it came from.
	added, err := s.foreignIn(ctx, p, next, Proposed{})
	if err != nil {
		return Workflow{}, err
	}
	next.Proposal = new(*d.Proposal)
	next.Proposal.Foreign = slices.Clone(d.Proposal.Foreign)
	had := valuesOf(d)
	for _, f := range added {
		if !slices.Contains(had, f.Value) {
			next.Proposal.Foreign = append(next.Proposal.Foreign, f)
		}
	}
	if next = shownDraft(next); len(next.Proposal.Foreign) >= foreign.MaxFound {
		return Workflow{}, errForeign
	}
	if err := s.p.Store.UpdateDraft(ctx, next, d.Version); err != nil {
		return Workflow{}, err
	}
	next.Version = d.Version + 1
	s.record(ctx, p, audit.WorkflowChanged, next, map[string]string{"draft": "true"})
	return next, nil
}

// enableDraft makes d the caller's workflow, at version 1 with d's id: as
// Create does, so its calls are confirmed only by a browser session.
func (s *Service) enableDraft(ctx context.Context, p identity.Principal, d Workflow, pol Policy) (Workflow, error) {
	w := d
	w.Proposal, w.Enabled, w.Version, w.CreatedAt, w.Manageable = nil, true, 1, d.UpdatedAt, true
	if err := s.clash(ctx, w); err != nil {
		return Workflow{}, err
	}
	limit := pol.Limits.WorkflowsPerChannel
	if w.Personal() {
		limit = pol.WorkflowsPerPerson
	}
	err := s.connected(ctx, Workflow{}, w, func(ctx context.Context) error {
		if err := s.p.Store.EnableDraft(ctx, w, d.Version, limit, eventOf(w)); err != nil {
			return err
		}
		return s.confirmIn(ctx, p, w)
	})
	if err != nil {
		return Workflow{}, err
	}
	s.record(ctx, p, audit.WorkflowEnabled, w)
	return w, nil
}

// ExpireDrafts deletes the drafts nobody enabled within DraftDays.
func (s *Service) ExpireDrafts(ctx context.Context) (int, error) {
	gone, err := s.p.Store.ExpireDrafts(ctx, s.p.Now().AddDate(0, 0, -DraftDays), expireAtOnce)
	for _, d := range gone {
		s.record(ctx, identity.Principal{}, audit.WorkflowDeleted, d, map[string]string{"draft": "true", "reason": "expired"})
	}
	return len(gone), err
}

// deleteDraft deletes the caller's draft id when no workflow of that id was
// found (err); its person may also once they lost the right to enable it.
func (s *Service) deleteDraft(ctx context.Context, id uuid.UUID, err error) error {
	d, p, err := s.orDraft(ctx, id, err)
	if err != nil {
		return err
	}
	if err := s.p.Store.DeleteDraft(ctx, p.UserID, id); err != nil {
		return err
	}
	s.record(ctx, p, audit.WorkflowDeleted, d, map[string]string{"draft": "true"})
	return nil
}
