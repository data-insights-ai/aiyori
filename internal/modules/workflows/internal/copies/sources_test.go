// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package copies_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit/audittest"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/copies"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

var now = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

// sources is what the release before left: webhooks, rules and tasks,
// with what the copy marked copied and set.
type sources struct {
	hooks    []integrations.Integration
	rules    []module.CopiedRule
	tasks    []module.CopiedTask
	copied   []uuid.UUID
	adopted  []uuid.UUID
	retired  map[uuid.UUID]bool // copied commands that became their workflow's endpoint
	sets     []set              // what SetCopySource set, in order
	failMark int                // how many marks fail, as an interrupted copy
	failSet  int                // how many sets fail
	gone     uuid.UUID          // a person who may no longer sign in
	admins   []uuid.UUID        // the people who are admins
	left     []uuid.UUID        // the people who left every channel
	outside  []uuid.UUID        // the people who read every public channel as no member
	onMark   func()             // an edit through the source's own operations, before its next mark
	audit    audittest.Recorder // what the copy recorded
}

// set is one SetCopySource.
type set struct {
	id uuid.UUID
	to module.CopySource
	by uuid.UUID
}

var errInterrupted = errors.New("interrupted")

func (s *sources) Uncopied(_ context.Context, after uuid.UUID, limit int) ([]integrations.Integration, error) {
	return uncopied(s.hooks, s.copied, after, limit, func(i integrations.Integration) uuid.UUID { return i.ID }), nil
}

func (s *sources) UncopiedRules(_ context.Context, after uuid.UUID, limit int) ([]module.CopiedRule, error) {
	return uncopied(s.rules, s.copied, after, limit, func(r module.CopiedRule) uuid.UUID { return r.ID }), nil
}

func (s *sources) UncopiedTasks(_ context.Context, after uuid.UUID, limit int) ([]module.CopiedTask, error) {
	return uncopied(s.tasks, s.copied, after, limit, func(t module.CopiedTask) uuid.UUID { return t.ID }), nil
}

func uncopied[T any](all []T, copied []uuid.UUID, after uuid.UUID, limit int, id func(T) uuid.UUID) []T {
	var out []T
	for _, x := range all {
		if !slices.Contains(copied, id(x)) && after.Compare(id(x)) < 0 && len(out) < limit {
			out = append(out, x)
		}
	}
	return out
}

// mark marks id copied, unless a failMark interrupts it.
func (s *sources) mark(id uuid.UUID) error {
	if s.failMark > 0 {
		s.failMark--
		return errInterrupted
	}
	if !slices.Contains(s.copied, id) {
		s.copied = append(s.copied, id)
	}
	return nil
}

func (s *sources) AdoptForWorkflow(_ context.Context, id uuid.UUID) error {
	s.adopted = append(s.adopted, id)
	return nil
}

func (s *sources) PrincipalOf(_ context.Context, userID, _ uuid.UUID) (identity.Principal, error) {
	if userID == s.gone {
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	role := identity.RoleMember
	if slices.Contains(s.admins, userID) {
		role = identity.RoleAdmin
	}
	return identity.Principal{UserID: userID, Role: role}, nil
}

// dms are the direct conversations opened, by agent.
var dms = map[uuid.UUID]uuid.UUID{}

func (s *sources) OpenDirect(ctx context.Context, others []uuid.UUID) (chat.ChannelView, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return chat.ChannelView{}, err
	}
	id, ok := dms[others[0]]
	if !ok {
		id = uuid.NewV7()
		dms[others[0]] = id
	}
	return chat.ChannelView{ID: id, Kind: chat.KindDirect}, nil
}

func newCopy(store *workflowstest.Store, src *sources) *copies.Service {
	c := copies.NewService(copies.Ports{
		Store: store, Webhooks: src, Rules: rulesOf{src}, Accounts: src, Directs: src, Channels: src, Audit: &src.audit,
		Now: func() time.Time { return now },
	})
	c.UsePrivileges(privileges{store, src})
	return c
}

// privileges answers as the workflows service does: a workspace workflow,
// or one whose owner is an admin, may reach internal hosts.
type privileges struct {
	store *workflowstest.Store
	src   *sources
}

func (p privileges) PrivilegedNow(ctx context.Context, id uuid.UUID) (bool, error) {
	w, err := p.store.Workflow(ctx, id)
	if err != nil {
		return false, nil
	}
	return w.Workspace() || slices.Contains(p.src.admins, w.OwnerID), nil
}

func ids(n int) []uuid.UUID {
	out := make([]uuid.UUID, n)
	for i := range out {
		out[i] = uuid.NewV7()
	}
	return out
}

// MarkCopiedAsRead marks a webhook only as it is now in hooks.
func (s *sources) MarkCopiedAsRead(_ context.Context, read integrations.Integration) error {
	s.edit()
	i := slices.IndexFunc(s.hooks, func(h integrations.Integration) bool { return h.ID == read.ID })
	if i < 0 {
		return fmt.Errorf("%w: %s", integrations.ErrNotFound, read.ID)
	}
	if s.hooks[i].URL != read.URL || s.hooks[i].CreatedBy != read.CreatedBy || (s.hooks[i].PausedAt == nil) != (read.PausedAt == nil) {
		return integrations.ErrConflict
	}
	return s.mark(read.ID)
}

// MarkCopied marks a rule or task only as it is now (Read).
func (s *sources) MarkCopied(_ context.Context, id uuid.UUID, read string) (bool, error) {
	s.edit()
	r := slices.IndexFunc(s.rules, func(r module.CopiedRule) bool { return r.ID == id })
	t := slices.IndexFunc(s.tasks, func(t module.CopiedTask) bool { return t.ID == id })
	switch {
	case r < 0 && t < 0:
		return false, module.ErrCopySourceGone
	case r >= 0 && s.rules[r].Read != read, t >= 0 && s.tasks[t].Read != read:
		return false, nil
	}
	return true, s.mark(id)
}

// edit runs onMark once, as a person who edits the source while it is
// copied.
func (s *sources) edit() {
	if f := s.onMark; f != nil {
		s.onMark = nil
		f()
	}
}

// state is what the source of id is, as its module says.
func (s *sources) state(id uuid.UUID) module.CopySource {
	marked := slices.Contains(s.copied, id)
	if i := slices.IndexFunc(s.hooks, func(h integrations.Integration) bool { return h.ID == id }); i >= 0 {
		st := of(marked, s.hooks[i].PausedAt != nil || s.retired[id])
		if st == module.CopySourceActive && s.hooks[i].Privileged {
			return module.CopySourcePrivileged
		}
		return st
	}
	if i := slices.IndexFunc(s.rules, func(r module.CopiedRule) bool { return r.ID == id }); i >= 0 {
		return of(marked, s.rules[i].Paused)
	}
	if slices.ContainsFunc(s.tasks, func(t module.CopiedTask) bool { return t.ID == id }) {
		return of(marked, false)
	}
	return module.CopySourceGone
}

func of(marked, paused bool) module.CopySource {
	switch {
	case !marked:
		return module.CopySourceUncopied
	case paused:
		return module.CopySourcePaused
	}
	return module.CopySourceActive
}

// CopySource implements copies.Webhooks.
func (s *sources) CopySource(_ context.Context, id uuid.UUID) (module.CopySource, error) {
	if !slices.ContainsFunc(s.hooks, func(h integrations.Integration) bool { return h.ID == id }) {
		return module.CopySourceGone, nil
	}
	return s.state(id), nil
}

// SetCopySource implements copies.Webhooks.
func (s *sources) SetCopySource(_ context.Context, id uuid.UUID, to module.CopySource, by uuid.UUID, mayReachInternal bool) error {
	i := slices.IndexFunc(s.hooks, func(h integrations.Integration) bool { return h.ID == id })
	if i < 0 {
		return nil
	}
	if err := s.setting(id, to, by); err != nil {
		return err
	}
	h := &s.hooks[i]
	switch to {
	case module.CopySourceGone:
		s.hooks = slices.Delete(s.hooks, i, i+1)
	case module.CopySourceActive:
		s.retired[id] = false
		if h.Kind != integrations.KindCommand {
			h.PausedAt, h.CreatedBy, h.Privileged = nil, by, h.Privileged && mayReachInternal
		}
	case module.CopySourcePaused:
		if h.Kind == integrations.KindCommand {
			s.retired[id] = true
		} else {
			h.PausedAt = &now
		}
	}
	return nil
}

// setting records a set, marked copied, unless a failSet refuses it.
func (s *sources) setting(id uuid.UUID, to module.CopySource, by uuid.UUID) error {
	if s.failSet > 0 {
		s.failSet--
		return errInterrupted
	}
	if s.retired == nil {
		s.retired = map[uuid.UUID]bool{}
	}
	s.sets = append(s.sets, set{id, to, by})
	if !slices.Contains(s.copied, id) {
		s.copied = append(s.copied, id)
	}
	return nil
}

// CopiedSources implements copies.Webhooks.
func (s *sources) CopiedSources(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, h := range s.hooks {
		out = append(out, h.ID)
	}
	return s.copiedOf(out, after, limit), nil
}

func (s *sources) copiedOf(all []uuid.UUID, after uuid.UUID, limit int) []uuid.UUID {
	out := slices.DeleteFunc(all, func(id uuid.UUID) bool { return !slices.Contains(s.copied, id) || after.Compare(id) >= 0 })
	slices.SortFunc(out, uuid.UUID.Compare)
	return out[:min(limit, len(out))]
}

// rulesOf is the sources as module.Copies: its rules and tasks.
type rulesOf struct{ *sources }

func (r rulesOf) CopySource(_ context.Context, id uuid.UUID) (module.CopySource, error) {
	if slices.ContainsFunc(r.hooks, func(h integrations.Integration) bool { return h.ID == id }) {
		return module.CopySourceGone, nil
	}
	return r.state(id), nil
}

func (r rulesOf) SetCopySource(_ context.Context, id uuid.UUID, to module.CopySource) error {
	ri := slices.IndexFunc(r.rules, func(c module.CopiedRule) bool { return c.ID == id })
	ti := slices.IndexFunc(r.tasks, func(t module.CopiedTask) bool { return t.ID == id })
	if ri < 0 && ti < 0 {
		return nil
	}
	if err := r.setting(id, to, uuid.UUID{}); err != nil {
		return err
	}
	switch {
	case ti >= 0 && to != module.CopySourceActive:
		r.tasks = slices.Delete(r.tasks, ti, ti+1) // a task has no pause: it goes
	case ri >= 0 && to == module.CopySourceGone:
		r.rules = slices.Delete(r.rules, ri, ri+1)
	case ri >= 0:
		r.rules[ri].Paused = to == module.CopySourcePaused
	}
	return nil
}

func (r rulesOf) CopiedSources(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, c := range r.rules {
		out = append(out, c.ID)
	}
	for _, t := range r.tasks {
		out = append(out, t.ID)
	}
	return r.copiedOf(out, after, limit), nil
}

var _ copies.Webhooks = (*sources)(nil)
var _ module.Copies = rulesOf{}

// Channel implements copies.Channels: a public channel, which a person
// who left reaches none of.
func (s *sources) Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || slices.Contains(s.left, p.UserID) {
		return chat.ChannelView{}, chat.ErrNotFound
	}
	v := chat.ChannelView{ID: id, Kind: chat.KindPublic, Role: chat.RoleMember}
	if slices.Contains(s.outside, p.UserID) {
		v.Role = ""
	}
	return v, nil
}
