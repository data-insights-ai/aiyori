// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

// Who reads and who manages a workflow: a channel's by whoever reads its
// channel, managed by its owners and the admins; a workspace workflow by
// the admins, and in a channel its label is on by that channel's people;
// a person's by that person alone.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/definition"
)

// read is a workflow the caller reads, with the caller and whether they
// manage it (nil) or why not: a channel's workflow for whoever reads its
// channel, a workspace workflow for admins alone, who manage it, a
// person's workflow for that person alone.
func (s *Service) read(ctx context.Context, id uuid.UUID) (Workflow, identity.Principal, error, error) {
	w, err := s.p.Store.Workflow(ctx, id)
	if err != nil {
		return Workflow{}, identity.Principal{}, nil, err
	}
	if w.Personal() {
		p, err := identity.PrincipalFrom(ctx)
		if err != nil {
			return Workflow{}, identity.Principal{}, nil, err
		}
		w, err = readOwn(p, w)
		return w, p, nil, err
	}
	if w.Workspace() {
		p, err := admin(ctx)
		if errors.Is(err, ErrForbidden) {
			// Others see it only in a channel its label is on (List).
			return Workflow{}, identity.Principal{}, nil, ErrNotFound
		}
		if err != nil {
			return Workflow{}, identity.Principal{}, nil, err
		}
		return w, p, nil, nil
	}
	p, c, err := s.reader(ctx, w.ChannelID)
	if err != nil {
		return Workflow{}, identity.Principal{}, nil, err
	}
	if !reaches(p, w) {
		return Workflow{}, identity.Principal{}, nil, ErrNotFound
	}
	return w, p, manager(p, c), nil
}

// admin is the caller when they act as an admin; ErrForbidden otherwise.
func admin(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return p, err
	}
	if !p.ActsAsAdmin() {
		return p, ErrForbidden
	}
	return p, nil
}

// brought are the workspace workflows the labels of channel c bring, as
// they stand there; none without the workspace workflows' part.
func (s *Service) brought(ctx context.Context, c chat.ChannelView) ([]Workflow, error) {
	if s.p.Workspaces == nil {
		return nil, nil
	}
	return s.p.Workspaces.Brought(ctx, c)
}

// reader is the caller and the channel they read.
func (s *Service) reader(ctx context.Context, channelID uuid.UUID) (identity.Principal, chat.ChannelView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, chat.ChannelView{}, err
	}
	c, err := s.p.Chat.Channel(ctx, channelID)
	if chat.Unreadable(err) {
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
// of w (docs/explanation/workflows.md, "API and MCP"); any other caller does. A stored
// definition the catalog no longer reads in full (a kind of a later
// release, a field it dropped) may name places the check cannot list, so
// such a key reaches none of it: the check fails closed.
func reaches(p identity.Principal, w Workflow) bool {
	if !p.Limited() {
		return true
	}
	if w.Personal() {
		return false // it has no channel, so none of the key's holds it
	}
	checked := definition.Check(w.Definition)
	if len(checked.Problems) > 0 {
		return false
	}
	return !slices.ContainsFunc(places(w.ChannelID, checked), func(id uuid.UUID) bool { return !p.Reaches(id) })
}

// Access returns a workflow the caller reads, as Get does, and whether
// they manage it: the checks the runs' operations share.
func (s *Service) Access(ctx context.Context, id uuid.UUID) (Workflow, identity.Principal, bool, error) {
	w, p, manage, err := s.read(ctx, id)
	if err != nil {
		return Workflow{}, identity.Principal{}, false, err
	}
	return w, p, manage == nil, nil
}

// AccessIn is Access for a workflow to start a run in channelID. A
// channel's workflow is read as Access reads it, whatever channelID says.
// A workspace workflow is read in a channel its label is on now by
// whoever reads that channel, as its list shows it; only the admins
// manage it (ADR 0037: the channel's owners see its runs there).
func (s *Service) AccessIn(ctx context.Context, id, channelID uuid.UUID) (Workflow, identity.Principal, bool, error) {
	return s.accessIn(ctx, id, channelID, true)
}

// AccessRuns is AccessIn for the runs a workflow has in channelID: a
// workspace workflow's by the run's own channel, whether or not its label
// is still on it, as its open runs there finish (ADR 0037).
func (s *Service) AccessRuns(ctx context.Context, id, channelID uuid.UUID) (Workflow, identity.Principal, bool, error) {
	return s.accessIn(ctx, id, channelID, false)
}

func (s *Service) accessIn(ctx context.Context, id, channelID uuid.UUID, labeled bool) (Workflow, identity.Principal, bool, error) {
	w, err := s.p.Store.Workflow(ctx, id)
	if err != nil {
		return Workflow{}, identity.Principal{}, false, err
	}
	if !w.Workspace() {
		return s.Access(ctx, id)
	}
	p, c, err := s.reader(ctx, channelID)
	if err != nil {
		return Workflow{}, identity.Principal{}, false, err
	}
	there, err := s.reachesChannel(ctx, c, id, labeled)
	if err != nil {
		return Workflow{}, identity.Principal{}, false, err
	}
	if !there {
		return Workflow{}, identity.Principal{}, false, ErrNotFound
	}
	return w.InChannel(channelID), p, p.ActsAsAdmin(), nil
}

// reachesChannel reports whether workspace workflow id is in channel c:
// its label brings it there now, or, unless labeled, it ran there, as a
// run whose channel lost the label finishes.
func (s *Service) reachesChannel(ctx context.Context, c chat.ChannelView, id uuid.UUID, labeled bool) (bool, error) {
	brought, err := s.brought(ctx, c)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(brought, func(b Workflow) bool { return b.ID == id }) {
		return true, nil
	}
	if labeled {
		return false, nil
	}
	ran, err := s.p.Store.Runs(ctx, id, c.ID, uuid.UUID{}, 1)
	return len(ran) > 0, err
}

// Reaches reports whether the caller reaches every place of w, as the
// workflows they list and change: a key limited to channels reaches only
// a workflow whose every place is one of them. The runs ask it of the
// version a run started with.
func Reaches(p identity.Principal, w Workflow) bool { return reaches(p, w) }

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

// MayCreate checks, without storing anything, that the caller may create
// r as Create would: a channel's owner or an admin where the policy lets
// them write, an admin for a workspace workflow. The definition is
// Validate's to check; an assistant template previews and applies its
// workflow parts with both (docs/explanation/templates.md).
func (s *Service) MayCreate(ctx context.Context, r Request) error {
	_, _, err := s.creator(ctx, r)
	return err
}
