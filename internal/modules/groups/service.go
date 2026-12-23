// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groups

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Service manages the groups and answers chat's Groups port.
type Service struct {
	p Ports
}

var _ chat.Groups = (*Service)(nil)

// NewService builds the service on p.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	if p.Audit == nil {
		p.Audit = noAudit{}
	}
	return &Service{p: p}
}

// Ports are what the service is built on, with its defaults, for the
// module's parts (claims).
func (s *Service) Ports() Ports { return s.p }

type noAudit struct{}

func (noAudit) Record(context.Context, audit.Entry) {}

// Groups lists every group by handle with its members, for everyone
// signed in: groups are part of the directory (docs/explanation/user-groups.md). A guest sees
// none (docs/explanation/guests.md).
func (s *Service) Groups(ctx context.Context) ([]Group, error) {
	if err := insider(ctx); err != nil {
		return nil, err
	}
	groups, err := s.p.Store.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	return s.withMembers(ctx, groups, s.GroupMembers)
}

// Group returns one group with its members, for everyone signed in but
// a guest.
func (s *Service) Group(ctx context.Context, id uuid.UUID) (Group, error) {
	if err := insider(ctx); err != nil {
		return Group{}, err
	}
	g, err := s.p.Store.ByID(ctx, id)
	if err != nil {
		return Group{}, err
	}
	out, err := s.withMembers(ctx, []Group{g}, s.GroupMembers)
	if err != nil {
		return Group{}, err
	}
	return out[0], nil
}

// membersOf reads the members of groups: the enabled people
// (Service.GroupMembers), or every account stored (Store.Members).
type membersOf func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error)

// withMembers adds to groups the members list reads and who manages each.
func (s *Service) withMembers(ctx context.Context, groups []Group, list membersOf) ([]Group, error) {
	ids := make([]uuid.UUID, len(groups))
	for i, g := range groups {
		ids[i] = g.ID
	}
	members, err := list(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read group members: %w", err)
	}
	names, err := s.providerNames(ctx, groups)
	if err != nil {
		return nil, err
	}
	for i := range groups {
		groups[i].Members = members[groups[i].ID]
		if by := cmp.Or(groups[i].ManagedBy, groups[i].ClaimProvider); by != nil {
			groups[i].ManagedByName = names[*by]
		}
	}
	return groups, nil
}

// providerNames names the providers that manage any of groups.
func (s *Service) providerNames(ctx context.Context, groups []Group) (map[uuid.UUID]string, error) {
	if s.p.Providers == nil || !slices.ContainsFunc(groups, func(g Group) bool { return g.ManagedBy != nil || g.ClaimProvider != nil }) {
		return nil, nil
	}
	names, err := s.p.Providers.ProviderNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("name the identity providers: %w", err)
	}
	return names, nil
}

// GroupMembers implements chat.Groups: an entry for each of the groups
// that exists, its enabled people in the order they were added. It checks
// no caller.
func (s *Service) GroupMembers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
	if len(ids) == 0 {
		return map[uuid.UUID][]uuid.UUID{}, nil
	}
	members, err := s.p.Store.Members(ctx, ids)
	if err != nil {
		return nil, err
	}
	// Groups share members; each account is asked once.
	var all []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, list := range members {
		for _, id := range list {
			if !seen[id] {
				seen[id] = true
				all = append(all, id)
			}
		}
	}
	people, err := s.p.People.InsidersOf(ctx, all)
	if err != nil {
		return nil, fmt.Errorf("read the members' accounts: %w", err)
	}
	enabled := make(map[uuid.UUID]bool, len(people))
	for _, id := range people {
		enabled[id] = true
	}
	for id, list := range members {
		members[id] = slices.DeleteFunc(list, func(u uuid.UUID) bool { return !enabled[u] })
	}
	return members, nil
}

// GroupNames implements chat.Groups: the display name of each of the
// groups that exists. It checks no caller.
func (s *Service) GroupNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	found, err := s.p.Store.ByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]string, len(found))
	for _, g := range found {
		out[g.ID] = g.DisplayName
	}
	return out, nil
}

// Create creates a group with the people it names, for those the
// workspace's GroupCreation allows. A key limited to channels creates
// none: a group is workspace-wide.
func (s *Service) Create(ctx context.Context, n New) (Group, error) {
	p, err := manager(ctx)
	if err != nil {
		return Group{}, err
	}
	w, err := s.p.Workspace.Workspace(ctx)
	if err != nil {
		return Group{}, err
	}
	if !w.GroupCreation.Allows(p) {
		return Group{}, identity.ErrForbidden
	}
	now := s.p.Now()
	g := Group{ID: uuid.NewV7(), CreatedBy: p.UserID, CreatedAt: now, UpdatedAt: now}
	if g.Handle, err = normalizeHandle(n.Handle); err != nil {
		return Group{}, err
	}
	if g.DisplayName, err = identity.NormalizeName("displayName", n.DisplayName); err != nil {
		return Group{}, err
	}
	var members []uuid.UUID
	for _, id := range n.Members {
		if !slices.Contains(members, id) {
			members = append(members, id)
		}
	}
	if err := s.checkMembers(ctx, members); err != nil {
		return Group{}, err
	}
	err = s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.Insert(ctx, g); err != nil {
			return err
		}
		for _, id := range members {
			if _, err := Join(ctx, tx, g.ID, id, now); err != nil {
				return err
			}
		}
		return tx.Emit(ctx, g.ID)
	})
	if err != nil {
		return Group{}, err
	}
	s.record(ctx, p, audit.GroupCreated, target(g.ID), nil)
	return s.Group(ctx, g.ID)
}

// checkMembers refuses ids (without repeats) that are no enabled person,
// and more than a group holds.
func (s *Service) checkMembers(ctx context.Context, ids []uuid.UUID) error {
	if len(ids) > MaxMembers {
		return fmt.Errorf("%w: memberIds: at most %d", identity.ErrInvalidInput, MaxMembers)
	}
	people, err := s.p.People.InsidersOf(ctx, ids)
	if err != nil {
		return err
	}
	if len(people) != len(ids) {
		return fmt.Errorf("%w: memberIds: only enabled people of the organization are members", identity.ErrInvalidInput)
	}
	return nil
}

// insider refuses a guest and anyone not signed in.
func insider(ctx context.Context) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if p.Guest() {
		return identity.ErrForbidden
	}
	return nil
}

// manager is the caller, unless a key limited to channels or a guest.
func manager(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if p.Limited() || p.Guest() {
		return identity.Principal{}, identity.ErrForbidden
	}
	return p, nil
}

// Update renames a group; its creator and admins may.
func (s *Service) Update(ctx context.Context, id uuid.UUID, c Change) (Group, error) {
	return s.change(ctx, id, uuid.UUID{}, audit.GroupUpdated, nil, func(ctx context.Context, tx Store, g *Group) (bool, error) {
		changed, err := c.apply(g)
		if err != nil || !changed {
			return false, err
		}
		return true, tx.Update(ctx, *g)
	})
}

// AddMember adds an enabled person to a group; its creator and admins
// may. A member already in it changes nothing.
func (s *Service) AddMember(ctx context.Context, id, userID uuid.UUID) (Group, error) {
	if err := s.checkMembers(ctx, []uuid.UUID{userID}); err != nil {
		return Group{}, err
	}
	member := map[string]string{"user": userID.String()}
	return s.change(ctx, id, uuid.UUID{}, audit.GroupMemberAdded, member, func(ctx context.Context, tx Store, g *Group) (bool, error) {
		n, err := tx.CountMembers(ctx, g.ID)
		if err != nil {
			return false, err
		}
		if n >= MaxMembers {
			return false, fmt.Errorf("%w: a group holds at most %d people", identity.ErrInvalidInput, MaxMembers)
		}
		return Join(ctx, tx, g.ID, userID, s.p.Now())
	})
}

// RemoveMember takes someone out of a group: its creator and admins may,
// and every member may leave.
func (s *Service) RemoveMember(ctx context.Context, id, userID uuid.UUID) (Group, error) {
	member := map[string]string{"user": userID.String()}
	return s.change(ctx, id, userID, audit.GroupMemberRemoved, member, func(ctx context.Context, tx Store, g *Group) (bool, error) {
		return Part(ctx, tx, g.ID, userID)
	})
}

// Delete deletes a group; its creator and admins may. Channels keep the
// members it brought in once (addChannelGroup); its links go, and those
// who came only through it leave.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := s.change(ctx, id, uuid.UUID{}, audit.GroupDeleted, nil, func(ctx context.Context, tx Store, g *Group) (bool, error) {
		if err := emptied(ctx, tx, g.ID); err != nil {
			return false, err
		}
		return true, tx.Delete(ctx, g.ID)
	})
	return err
}

// change runs fn on the locked group for its creator or an admin (or for
// self, the account leaving, when not zero), and when it changed something
// tells everyone (EventUpdated) and records action after the commit.
func (s *Service) change(ctx context.Context, id, self uuid.UUID, action audit.Action, details map[string]string,
	fn func(context.Context, Store, *Group) (bool, error),
) (Group, error) {
	p, err := manager(ctx)
	if err != nil {
		return Group{}, err
	}
	var changed bool
	err = s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		g, err := tx.ForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if !g.managedBy(p) && self != p.UserID {
			return identity.ErrForbidden
		}
		if g.ManagedBy != nil {
			return errManaged
		}
		if err := refuseMembers(g, action); err != nil {
			return err
		}
		if err := s.creatorOnly(ctx, g, p, self, action); err != nil {
			return err
		}
		g.UpdatedAt = s.p.Now()
		if changed, err = fn(ctx, tx, &g); err != nil || !changed {
			return err
		}
		return tx.Emit(ctx, id)
	})
	if err != nil {
		return Group{}, err
	}
	if changed {
		s.record(ctx, p, action, target(id), details)
	}
	if action == audit.GroupDeleted {
		return Group{}, nil
	}
	return s.Group(ctx, id)
}

func (s *Service) record(ctx context.Context, p identity.Principal, action audit.Action, target string, details map[string]string) {
	s.p.Audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

// refuseMembers refuses a change by hand of the members of a group whose
// members a claim sets.
func refuseMembers(g Group, action audit.Action) error {
	switch {
	case action != audit.GroupMemberAdded && action != audit.GroupMemberRemoved:
		return nil
	case g.ClaimProvider != nil:
		return errClaimed
	}
	return nil
}

// creatorOnly refuses an admin who is not the group's creator a change of
// its members (leaving aside) while it is linked to a private channel:
// adding themselves would let them into the channel (docs/explanation/user-groups.md). They may
// still delete the group or unlink it.
func (s *Service) creatorOnly(ctx context.Context, g Group, p identity.Principal, self uuid.UUID, action audit.Action) error {
	members := action == audit.GroupMemberAdded || action == audit.GroupMemberRemoved && self != p.UserID
	if !members || g.CreatedBy == p.UserID || s.p.Channels == nil {
		return nil
	}
	private, err := s.p.Channels.LinkedToPrivate(ctx, g.ID)
	if err != nil {
		return fmt.Errorf("read the group's links: %w", err)
	}
	if private {
		return errPrivateLink
	}
	return nil
}
