// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// Service is the module's facade.
type Service struct{ p Ports }

// NewService returns the service on p; Now defaults to time.Now.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	return &Service{p: p}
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

// List returns the workflows of a channel the caller reads. A key
// limited to channels sees only those whose every place is one of them.
func (s *Service) List(ctx context.Context, channelID uuid.UUID) ([]Workflow, error) {
	p, c, err := s.reader(ctx, channelID)
	if err != nil {
		return nil, err
	}
	all, err := s.p.Store.Workflows(ctx, channelID)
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
	return out, nil
}

// Get returns a workflow of a channel the caller reads.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Workflow, error) {
	w, p, c, err := s.read(ctx, id)
	if err != nil {
		return Workflow{}, err
	}
	w.Manageable = manager(p, c) == nil
	return w, nil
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

// Validate checks a request without storing it: every problem, the
// places and who pays each assistant step. It needs the caller to read
// the channel, not to manage it.
func (s *Service) Validate(ctx context.Context, r Request) (Validation, error) {
	var v Validation
	if r.Scope != ScopeChannel {
		v.Problems = append(v.Problems, Problem{Path: "/scope", Message: "channel"})
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(r.Name)); n == 0 || n > MaxNameLen {
		v.Problems = append(v.Problems, Problem{Path: "/name", Message: fmt.Sprintf("a name of 1 to %d characters", MaxNameLen)})
	}
	_, c, err := s.reader(ctx, r.ChannelID)
	switch {
	case err != nil:
		return Validation{}, err
	case c.Kind == chat.KindDirect || c.Encrypted:
		v.Problems = append(v.Problems, Problem{Path: "/channelId", Message: "a channel that is not direct or end-to-end encrypted"})
	}
	checked := definition.Check(r.Definition)
	for _, pr := range checked.Problems {
		v.Problems = append(v.Problems, Problem{Path: "/definition" + pr.Path, Message: pr.Message})
	}
	more, err := s.checkNamed(ctx, checked)
	if err != nil {
		return Validation{}, err
	}
	v.Problems = append(v.Problems, more...)
	for _, e := range checked.Examples {
		v.Examples = append(v.Examples, Example{Path: "/definition" + e.Path, Type: string(e.Type), Label: e.Label})
	}
	v.Places = places(r.ChannelID, checked)
	v.Payers = payers(r.ChannelID, checked)
	return v, nil
}

// Create stores a channel's workflow at version 1, owned by the caller.
func (s *Service) Create(ctx context.Context, r Request) (Workflow, error) {
	p, err := s.manages(ctx, r.ChannelID)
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
		Enabled: r.Enabled == nil || *r.Enabled, Version: 1, Definition: r.Definition, CreatedAt: now, UpdatedAt: now, Manageable: true,
	}
	if err := s.p.Store.Insert(ctx, w, MaxPerChannel, eventOf(w)); err != nil {
		return Workflow{}, err
	}
	s.record(ctx, p, audit.WorkflowCreated, w)
	return w, nil
}

// Update changes a workflow of a channel the caller manages that is still
// at ch.Version.
func (s *Service) Update(ctx context.Context, id uuid.UUID, ch Change) (Workflow, error) {
	w, p, c, err := s.read(ctx, id)
	if err != nil {
		return Workflow{}, err
	}
	if err := manager(p, c); err != nil {
		return Workflow{}, err
	}
	if ch.Version != w.Version {
		return Workflow{}, fmt.Errorf("%w: the workflow is at version %d", ErrConflict, w.Version)
	}
	next, err := s.changed(ctx, w, ch, takesOver(w, ch))
	if err != nil {
		return Workflow{}, err
	}
	if takesOver(w, ch) {
		next.OwnerID = p.UserID
	}
	newVersion := ch.Definition != nil
	if newVersion {
		next.Version++
	}
	next.UpdatedAt = s.p.Now()
	if ch.Enabled != nil && *ch.Enabled && !w.Enabled {
		if err := s.usableAccount(ctx, w); err != nil {
			return Workflow{}, err
		}
	}
	if err := s.p.Store.Update(ctx, next, w, newVersion, p.UserID, eventOf(next)); err != nil {
		return Workflow{}, err
	}
	s.recordChange(ctx, p, w, next)
	next.Manageable = true
	return next, nil
}

// takesOver reports whether ch makes its caller the workflow's owner:
// a new definition or enabling it again. The workflow then acts with the
// caller's rights, against which the definition is checked, never with
// those of an owner who did not write or enable it (ADR 0037,
// "Identity"). Renaming and disabling leave the owner.
func takesOver(w Workflow, ch Change) bool {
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
		next.Enabled = *ch.Enabled
	}
	if ch.Definition != nil {
		next.Definition = ch.Definition
	}
	if !full {
		if n := utf8.RuneCountInString(next.Name); n == 0 || n > MaxNameLen {
			return Workflow{}, &Invalid{Problems: []Problem{{Path: "/name", Message: fmt.Sprintf("a name of 1 to %d characters", MaxNameLen)}}}
		}
		return next, nil
	}
	v, err := s.Validate(ctx, Request{Scope: next.Scope, ChannelID: next.ChannelID, Name: next.Name, Definition: next.Definition})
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
	w, p, c, err := s.read(ctx, id)
	if err != nil {
		return err
	}
	if err := manager(p, c); err != nil {
		return err
	}
	// The store retires the workflow's account in a job enqueued with the
	// delete: it leaves its places and is disabled, retried until done.
	if err := s.p.Store.Delete(ctx, id, eventOf(w)); err != nil {
		return err
	}
	s.record(ctx, p, audit.WorkflowDeleted, w)
	return nil
}

// read is a workflow the caller reads, with the caller and its channel.
func (s *Service) read(ctx context.Context, id uuid.UUID) (Workflow, identity.Principal, chat.ChannelView, error) {
	w, err := s.p.Store.Workflow(ctx, id)
	if err != nil {
		return Workflow{}, identity.Principal{}, chat.ChannelView{}, err
	}
	p, c, err := s.reader(ctx, w.ChannelID)
	if err != nil {
		return Workflow{}, identity.Principal{}, chat.ChannelView{}, err
	}
	if !reaches(p, w) {
		return Workflow{}, identity.Principal{}, chat.ChannelView{}, ErrNotFound
	}
	return w, p, c, nil
}

// reader is the caller and the channel they read.
func (s *Service) reader(ctx context.Context, channelID uuid.UUID) (identity.Principal, chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, chat.ChannelView{}, err
	}
	c, err := s.p.Chat.Channel(ctx, channelID)
	if errors.Is(err, chat.ErrNotFound) || errors.Is(err, chat.ErrForbidden) {
		return identity.Principal{}, chat.ChannelView{}, ErrNotFound
	}
	return p, c, err
}

// manages checks that the caller manages the channel's workflows.
func (s *Service) manages(ctx context.Context, channelID uuid.UUID) (identity.Principal, error) {
	p, c, err := s.reader(ctx, channelID)
	if err != nil {
		return identity.Principal{}, err
	}
	return p, manager(p, c)
}

// manager lets a channel's owners and the workspace's admins manage its
// workflows, as its event rules: the channel side pays their assistant
// steps. A direct conversation is its people's own, and an encrypted one
// is never a place (ADR 0037).
func manager(p identity.Principal, c chat.ChannelView) error {
	if c.Kind == chat.KindDirect || c.Encrypted {
		return fmt.Errorf("%w: channelId: a channel that is not direct or end-to-end encrypted", ErrInvalidInput)
	}
	if c.Role != chat.RoleOwner && !p.ActsAsAdmin() {
		return ErrForbidden
	}
	return nil
}

// reaches reports whether a key limited to channels reaches every place
// of w (ADR 0037, "API and MCP"); any other caller does. A stored
// definition the catalog no longer reads in full (a kind of a later
// release, a field it dropped) may name places the check cannot list, so
// such a key reaches none of it: the check fails closed.
func reaches(p identity.Principal, w Workflow) bool {
	if !p.Limited() {
		return true
	}
	checked := definition.Check(w.Definition)
	if len(checked.Problems) > 0 {
		return false
	}
	return !slices.ContainsFunc(places(w.ChannelID, checked), func(id uuid.UUID) bool { return !p.Reaches(id) })
}

// record audits a workflow's change by identifiers only, never its texts.
func (s *Service) record(ctx context.Context, p identity.Principal, action audit.Action, w Workflow) {
	s.p.Audit.Record(ctx, audit.Entry{
		Action: action, Target: "workflows/" + w.ID.String(), Actor: p.UserID, KeyID: p.KeyID, Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"channelId": w.ChannelID.String(), "version": strconv.Itoa(w.Version)},
	})
}

// recordChange audits a new version or name, and a change of state.
func (s *Service) recordChange(ctx context.Context, p identity.Principal, before, after Workflow) {
	if before.Version != after.Version || before.Name != after.Name {
		s.record(ctx, p, audit.WorkflowChanged, after)
	}
	switch {
	case !before.Enabled && after.Enabled:
		s.record(ctx, p, audit.WorkflowEnabled, after)
	case before.Enabled && !after.Enabled:
		s.record(ctx, p, audit.WorkflowPaused, after)
	}
}

// storable is v with a problem for each example value: a workflow that
// is stored acts, so every target in it is an id or a reference (ADR
// 0037: examples are for validateWorkflow).
func storable(v Validation) Validation {
	for _, e := range v.Examples {
		v.Problems = append(v.Problems, Problem{Path: e.Path, Message: "an example value; put the id of a " + e.Type + " here"})
	}
	return v
}

// Access returns a workflow the caller reads, as Get does, and whether
// they manage it: the checks the runs' operations share.
func (s *Service) Access(ctx context.Context, id uuid.UUID) (Workflow, identity.Principal, bool, error) {
	w, p, c, err := s.read(ctx, id)
	if err != nil {
		return Workflow{}, identity.Principal{}, false, err
	}
	return w, p, manager(p, c) == nil, nil
}

// Pause disables a workflow for the engine, with no caller: its owner
// lost the rights a step needs, or its runs failed in a row (ADR 0037,
// "Identity", "Limits"). The owner stays, so whoever enables it again
// takes it over; a workflow changed meanwhile is left as it is. The
// owner is told, once per reason and day.
func (s *Service) Pause(ctx context.Context, w Workflow, reason string) error {
	if !w.Enabled {
		return nil
	}
	next := w
	next.Enabled, next.UpdatedAt = false, s.p.Now()
	ev := eventOf(next)
	ev.Notices = PausedNotice(w, reason, next.UpdatedAt)
	err := s.p.Store.Update(ctx, next, w, false, uuid.UUID{}, ev)
	if errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	s.p.Audit.Record(ctx, audit.Entry{
		Action: audit.WorkflowPaused, Target: "workflows/" + w.ID.String(), Outcome: audit.OutcomeSuccess,
		Details: map[string]string{"channelId": w.ChannelID.String(), "reason": reason},
	})
	return nil
}

// Reaches reports whether the caller reaches every place of w, as the
// workflows they list and change: a key limited to channels reaches only
// a workflow whose every place is one of them. The runs ask it of the
// version a run started with.
func Reaches(p identity.Principal, w Workflow) bool { return reaches(p, w) }
