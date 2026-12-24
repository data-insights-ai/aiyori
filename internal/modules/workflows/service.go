// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// Service is the module's facade.
type Service struct {
	p Ports
	m Metrics
}

// NewService returns the service on p; Now defaults to time.Now.
func NewService(p Ports) *Service {
	if p.Ceilings == (Limits{}) {
		p.Ceilings = DefaultCeilings
	}
	if p.Integrations == nil {
		p.Integrations = noIntegrations{}
	}
	if p.Now == nil {
		p.Now = time.Now
	}
	return &Service{p: p, m: Measures()}
}

// Kinds is the catalog of trigger and step kinds.
func (s *Service) Kinds() (triggers, steps []Kind) {
	t, st := definition.Catalog()
	conv := func(in []definition.Schema) []Kind {
		out := make([]Kind, len(in))
		for i, k := range in {
			out[i] = Kind{Kind: k.Kind, Fields: k.Fields, Results: k.Results}
		}
		return out
	}
	return conv(t), conv(st)
}

// List returns the workflows of a channel the caller reads: its own, and
// the workspace workflows its labels bring, each as it stands there (in
// the channel, with its label; disabled where it paused there). Only
// admins manage those. A key limited to channels sees only those whose
// every place is one of them.
func (s *Service) List(ctx context.Context, channelID uuid.UUID) ([]Workflow, error) {
	p, c, err := s.reader(ctx, channelID)
	if err != nil {
		return nil, err
	}
	all, err := s.p.Store.Workflows(ctx, channelID)
	if err != nil {
		return nil, err
	}
	brought, err := s.brought(ctx, c)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, w := range all {
		if reaches(p, w) {
			w.Manageable = manager(p, c) == nil
			out = append(out, w)
		}
	}
	for _, w := range brought {
		if w = w.InChannel(channelID); reaches(p, w) {
			w.Manageable = p.ActsAsAdmin()
			out = append(out, w)
		}
	}
	return out, s.shadowed(ctx, out)
}

// Get returns a workflow of a channel the caller reads, or a workspace
// workflow for an admin.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Workflow, error) {
	w, _, manage, err := s.read(ctx, id)
	if err != nil {
		return Workflow{}, err
	}
	w.Manageable = manage == nil
	one := []Workflow{w}
	err = s.shadowed(ctx, one)
	return one[0], err
}

// Versions returns up to limit versions of a workflow the caller reads
// below before, the newest first. A key limited to channels gets only
// the versions whose every place is one of them: an older version may
// have named a place the current one does not, and one the catalog no
// longer reads in full is left out (reaches fails closed). next is the
// cursor of the page after, counted on the versions read, so one left
// out does not end the list early; 0 when there is none.
func (s *Service) Versions(ctx context.Context, id uuid.UUID, before, limit int) (vs []Version, next int, err error) {
	w, p, _, err := s.read(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	vs, err = s.p.Store.Versions(ctx, id, before, limit)
	if err != nil {
		return nil, 0, err
	}
	if n := len(vs); n == limit && vs[n-1].Number > 1 {
		next = vs[n-1].Number
	}
	return slices.DeleteFunc(vs, func(v Version) bool {
		at := w
		at.Definition = v.Definition
		return !reaches(p, at)
	}), next, nil
}

// Create stores a channel's workflow at version 1, owned by the caller,
// a workspace workflow for an admin, which has no owner and is written
// by them, or a person's own workflow, owned by them.
func (s *Service) Create(ctx context.Context, r Request) (Workflow, error) {
	p, pol, err := s.creator(ctx, r)
	if err != nil {
		return Workflow{}, err
	}
	v, err := s.Validate(ctx, r)
	if err != nil {
		return Workflow{}, err
	}
	if v = storable(v); len(v.Problems) > 0 {
		return Workflow{}, &Invalid{Problems: v.Problems}
	}
	now := s.p.Now()
	w := Workflow{
		ID: uuid.NewV7(), Scope: r.Scope, ChannelID: r.ChannelID, OwnerID: p.UserID, Name: strings.TrimSpace(r.Name),
		Enabled: r.Enabled == nil || *r.Enabled, Version: 1, Definition: r.Definition, Autonomy: identity.AutonomyAct,
		CreatedAt: now, UpdatedAt: now, Manageable: true,
	}
	if r.Scope == ScopeWorkspace {
		w.OwnerID, w.LabelID, w.WrittenBy = uuid.UUID{}, r.LabelID, p.UserID
	}
	if err := s.clash(ctx, w); err != nil {
		return Workflow{}, err
	}
	limit := pol.Limits.WorkflowsPerChannel
	if w.Personal() {
		limit = pol.WorkflowsPerPerson
	}
	err = s.connected(ctx, w.ID, nil, w.Definition, func(ctx context.Context) error {
		if w, err = s.insert(ctx, w, limit); err != nil {
			return err
		}
		return s.confirmIn(ctx, p, w)
	})
	if err != nil {
		return Workflow{}, err
	}
	s.record(ctx, p, audit.WorkflowCreated, w)
	return w, nil
}

// creator is the caller who may create r and the policy that holds: a
// channel's owner or an admin where the policy lets them write, and for
// a workspace workflow an admin, under the workspace's policy; a
// person's workflow its person, under the workspace's limits.
func (s *Service) creator(ctx context.Context, r Request) (identity.Principal, Policy, error) {
	if r.Scope == ScopePerson {
		// Every person keeps their own while the policy lets them, whatever
		// it says of who creates a channel's; its limits are the workspace's.
		p, err := s.person(ctx)
		if err != nil {
			return p, Policy{}, err
		}
		if p.Limited() {
			return p, Policy{}, fmt.Errorf("%w: a key limited to channels reaches no workflow without a channel", ErrForbidden)
		}
		pol, err := s.personPolicy(ctx)
		return p, pol, err
	}
	if r.Scope == ScopeWorkspace {
		p, err := admin(ctx)
		if err != nil {
			return p, Policy{}, err
		}
		pol, err := s.ForChannel(ctx, uuid.UUID{})
		return p, pol, err
	}
	p, err := s.manages(ctx, r.ChannelID)
	if err != nil {
		return p, Policy{}, err
	}
	pol, err := s.mayWrite(ctx, p, r.ChannelID)
	return p, pol, err
}

// insert stores w at version 1: a workspace workflow with its own
// account (Workspaces.Insert).
func (s *Service) insert(ctx context.Context, w Workflow, limit int) (Workflow, error) {
	if !w.Workspace() {
		return w, s.p.Store.Insert(ctx, w, limit, eventOf(w))
	}
	w, err := s.p.Workspaces.Insert(ctx, w, limit)
	w.WrittenBy = uuid.UUID{}
	return w, err
}

// Update changes a workflow of a channel the caller manages that is still
// at ch.Version.
func (s *Service) Update(ctx context.Context, id uuid.UUID, ch Change) (Workflow, error) {
	w, p, manage, err := s.read(ctx, id)
	if err != nil {
		return Workflow{}, err
	}
	if manage != nil {
		return Workflow{}, manage
	}
	if ch.Version != w.Version {
		return Workflow{}, fmt.Errorf("%w: it is at version %d", ErrStale, w.Version)
	}
	next, err := s.nextOf(ctx, p, w, ch)
	if err != nil {
		return Workflow{}, err
	}
	newVersion := ch.Definition != nil
	// A version written ends a copy's own limits (the store's too).
	next.CopyLimits = w.CopyLimits && !newVersion
	// A workspace workflow is enabled also while it is: that resumes it
	// in every channel it paused in.
	enabling := ch.Enabled != nil && *ch.Enabled && (!w.Enabled || w.Workspace())
	if enabling {
		if err := s.usableAccount(ctx, w); err != nil {
			return Workflow{}, err
		}
	}
	if enabling || newVersion {
		if err := s.clash(ctx, next); err != nil {
			return Workflow{}, err
		}
	}
	save := func(ctx context.Context) error { return s.save(ctx, p, next, w, newVersion, enabling) }
	if newVersion || next.OwnerID != w.OwnerID {
		// A new owner has not agreed to who reads what it writes.
		err = s.connected(ctx, w.ID, w.Definition, next.Definition, save)
	} else {
		err = save(ctx)
	}
	if err != nil {
		return Workflow{}, err
	}
	s.recordChange(ctx, p, w, next)
	next.Manageable = true
	return next, nil
}

// nextOf is w as p's change ch makes it: a channel's workflow taken over
// (takesOver) becomes p's, where the policy lets p write; a new
// definition is a new version.
func (s *Service) nextOf(ctx context.Context, p identity.Principal, w Workflow, ch Change) (Workflow, error) {
	takes := takesOver(w, ch)
	// A person's workflow stays its person's, the only one who changes it.
	owns := takes && !w.Workspace() && !w.Personal()
	if owns {
		if _, err := s.mayWrite(ctx, p, w.ChannelID); err != nil {
			return Workflow{}, err
		}
	}
	if w.Personal() && (ch.Definition != nil || ch.Enabled != nil && *ch.Enabled) {
		if _, err := s.personPolicy(ctx); err != nil {
			return Workflow{}, err
		}
	}
	next, err := s.changed(ctx, w, ch, takes)
	if err != nil {
		return Workflow{}, err
	}
	if owns {
		next.OwnerID = p.UserID
	}
	if ch.Definition != nil {
		next.Version++
	}
	next.UpdatedAt = s.p.Now()
	return next, nil
}

// save stores next over read as p wrote it: a workspace workflow through
// its part, which resumes it everywhere when it is enabled. A version p
// wrote or enabled in a browser session is confirmed with it.
func (s *Service) save(ctx context.Context, p identity.Principal, next, read Workflow, newVersion, enabling bool) error {
	var err error
	if read.Workspace() {
		err = s.p.Workspaces.Save(ctx, next, read, newVersion, p.UserID, enabling)
	} else {
		ev := eventOf(read, next)
		ev.Enables = newVersion || enabling
		err = s.p.Store.Update(ctx, next, read, newVersion, p.UserID, ev)
	}
	if err != nil || !newVersion && !enabling {
		return err
	}
	return s.confirmIn(ctx, p, next)
}

// takesOver reports whether ch makes its caller the workflow's owner:
// a new definition or enabling it again. The workflow then acts with the
// caller's rights, against which the definition is checked, never with
// those of an owner who did not write or enable it (docs/explanation/workflows.md,
// "Identity"). Renaming and disabling leave the owner. A workspace
// workflow has none: a new definition is checked as the admin who
// writes it.
func takesOver(w Workflow, ch Change) bool {
	if w.Workspace() {
		return ch.Definition != nil
	}
	return ch.Definition != nil || (ch.Enabled != nil && *ch.Enabled && !w.Enabled)
}

// changed is w with ch applied. What takes the workflow over is checked
// in full as the caller; a rename only for its name, so a manager can
// always disable a workflow, also one whose places they do not read.
func (s *Service) changed(ctx context.Context, w Workflow, ch Change, full bool) (Workflow, error) {
	next := w
	if ch.Name != nil {
		next.Name = strings.TrimSpace(*ch.Name)
	}
	if ch.Enabled != nil {
		next.Enabled, next.PausedReason = *ch.Enabled, "" // a person's choice ends the engine's pause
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
	if !full {
		if n := utf8.RuneCountInString(next.Name); n == 0 || n > MaxNameLen {
			return Workflow{}, &Invalid{Problems: []Problem{problem("/name", definition.CodeName, definition.Params{"max": MaxNameLen})}}
		}
		return next, nil
	}
	v, err := s.Validate(ctx, Request{
		Scope: next.Scope, ChannelID: next.ChannelID, LabelID: next.LabelID, Name: next.Name, Definition: next.Definition,
	})
	if err != nil {
		return Workflow{}, err
	}
	if v = storable(v); len(v.Problems) > 0 {
		return Workflow{}, &Invalid{Problems: v.Problems}
	}
	return next, nil
}

// Delete removes a workflow of a channel the caller manages, with its
// versions.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	w, p, manage, err := s.read(ctx, id)
	if err != nil {
		return err
	}
	if manage != nil {
		return manage
	}
	ev, err := s.eventOf(ctx, w)
	if err != nil {
		return err
	}
	// First its token stops taking posts and its queued calls go, so a
	// delete that fails after leaves a workflow whose delete is retried,
	// never rows of a workflow that is gone.
	if err := s.p.Integrations.RemoveWorkflow(ctx, id); err != nil {
		return err
	}
	// The store retires the workflow's account in a job enqueued with the
	// delete: it leaves its places and is disabled, retried until done.
	err = s.p.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.p.Store.Delete(ctx, id, s.p.Held, ev); err != nil || s.p.DataSets == nil {
			return err
		}
		return s.p.DataSets.Disconnect(ctx, id)
	})
	if err != nil {
		return err
	}
	s.record(ctx, p, audit.WorkflowDeleted, w)
	return nil
}

// MayCreate checks, without storing anything, that the caller may create
// r as Create would: a channel's owner or an admin where the policy lets
// them write, an admin for a workspace workflow. The definition is
// Validate's to check; an assistant template previews and applies its
// workflow parts with both (docs/explanation/templates.md).
func (s *Service) MayCreate(ctx context.Context, r Request) error {
	_, _, err := s.creator(ctx, r)
	return err
}
