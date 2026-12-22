// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package groups

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// errManaged refuses a change by hand of a group a provider manages: it
// changes there, and would come back with the next sync otherwise.
var errManaged = fmt.Errorf("%w: the group is managed by its identity provider; change it there", identity.ErrConflict)

// errClaimed refuses a change by hand of a claim-managed group's members:
// the next sign-in sets them again.
var errClaimed = fmt.Errorf("%w: a sign-on provider's group claim sets the group's members at each sign-in; change them there", identity.ErrConflict)

// errPrivateLink refuses anyone but its creator a change of the members of
// a group linked to a private channel.
var errPrivateLink = fmt.Errorf("%w: only the group's creator changes its members while it is linked to a private channel", identity.ErrForbidden)

// errNoProviders refuses a managed group in a core built without
// identity's provisioning.
var errNoProviders = errors.New("groups: managed groups need identity's provisioning")

// Managed is what a provider's provisioning (SCIM) sets of a group: its id
// for it, its name and its members. The handle follows the name.
type Managed struct {
	ExternalID, DisplayName string
	Members                 []uuid.UUID
}

// ManagedQuery filters a provider's groups by name or its id for them
// and pages them: Offset from 0, at most Limit.
type ManagedQuery struct {
	DisplayName, ExternalID string
	Offset, Limit           int
}

// MaxPage is the most groups one page lists.
const MaxPage = 100

// The steps below take the connection whose request it is, which the
// scim module checked (identity's provisioning.Service.Caller): its
// service account acts, and only its provider's groups are found. The
// provider reads and changes a group's members it manages (managedMembers),
// disabled ones too, so what it leaves out of a group is what it took
// out; everyone else sees the enabled ones (GroupMembers).

// ManagedGroups lists by's provider's groups by q.
func (s *Service) ManagedGroups(ctx context.Context, by identity.ProvisioningAccount, q ManagedQuery) ([]Group, int, error) {
	q.Offset, q.Limit = max(q.Offset, 0), min(max(q.Limit, 0), MaxPage)
	found, total, err := s.p.Store.Managed(ctx, by.ProviderID, q)
	if err != nil {
		return nil, 0, err
	}
	found, err = s.withMembers(ctx, found, s.managedMembers(by))
	return found, total, err
}

// managedMembers are the groups' members by's provider manages: not one it
// removed, whose membership ends with the group's next change if it did
// not with the removal (LeaveManaged).
func (s *Service) managedMembers(by identity.ProvisioningAccount) membersOf {
	return func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID][]uuid.UUID, error) {
		members, err := s.p.Store.Members(ctx, ids)
		if err != nil {
			return nil, err
		}
		// Groups share members; identity is asked once for all of them.
		all := map[uuid.UUID]bool{}
		for _, of := range members {
			for _, id := range of {
				all[id] = true
			}
		}
		own, err := s.managedBy(ctx, by, slices.Collect(maps.Keys(all)))
		if err != nil {
			return nil, err
		}
		for id, of := range members {
			members[id] = slices.DeleteFunc(of, func(member uuid.UUID) bool { return !own[member] })
		}
		return members, nil
	}
}

// own are those of ids by's provider manages, in their order.
func (s *Service) own(ctx context.Context, by identity.ProvisioningAccount, ids []uuid.UUID) ([]uuid.UUID, error) {
	own, err := s.managedBy(ctx, by, ids)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !own[id] }), nil
}

// managedBy is the set of those of ids by's provider manages.
func (s *Service) managedBy(ctx context.Context, by identity.ProvisioningAccount, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	if s.p.Providers == nil {
		return nil, errNoProviders
	}
	managed, err := s.p.Providers.ManagedOf(ctx, by.ProviderID, ids)
	if err != nil {
		return nil, err
	}
	own := make(map[uuid.UUID]bool, len(managed))
	for _, id := range managed {
		own[id] = true
	}
	return own, nil
}

// ManagedGroup is one of by's provider's groups; identity.ErrNotFound for
// any other.
func (s *Service) ManagedGroup(ctx context.Context, by identity.ProvisioningAccount, id uuid.UUID) (Group, error) {
	g, err := s.p.Store.ByID(ctx, id)
	if err != nil {
		return Group{}, err
	}
	if g.ManagedBy == nil || *g.ManagedBy != by.ProviderID {
		return Group{}, identity.ErrNotFound
	}
	out, err := s.withMembers(ctx, []Group{g}, s.managedMembers(by))
	if err != nil {
		return Group{}, err
	}
	return out[0], nil
}

// CreateManaged creates a group for by's provider, its handle made of the
// name (a number added while another group has it). Members are only
// accounts the provider manages (else identity.ErrInvalidInput), disabled
// ones too.
func (s *Service) CreateManaged(ctx context.Context, by identity.ProvisioningAccount, m Managed) (Group, error) {
	m, err := s.checkManaged(ctx, by, m, nil)
	if err != nil {
		return Group{}, err
	}
	if m.DisplayName == "" {
		return Group{}, fmt.Errorf("%w: displayName: a name with something visible", identity.ErrInvalidInput)
	}
	now := s.p.Now()
	g := Group{ID: uuid.NewV7(), DisplayName: m.DisplayName, CreatedBy: by.AccountID, CreatedAt: now, UpdatedAt: now,
		ManagedBy: &by.ProviderID, ExternalID: m.ExternalID}
	err = s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := insertFree(ctx, tx, &g); err != nil {
			return err
		}
		for _, id := range m.Members {
			if _, err := Join(ctx, tx, g.ID, id, now); err != nil {
				return err
			}
		}
		return tx.Emit(ctx, g.ID)
	})
	if err != nil {
		return Group{}, err
	}
	s.recordBy(ctx, by, audit.GroupCreated, g.ID, map[string]string{"provider": by.ProviderID.String()})
	return s.ManagedGroup(ctx, by, g.ID)
}

// insertFree inserts g under the first free handle its name gives.
func insertFree(ctx context.Context, tx Store, g *Group) error {
	base := handleOf(g.DisplayName)
	for n := 1; n <= 9; n++ {
		g.Handle = base
		if n > 1 {
			g.Handle = base[:min(len(base), 37)] + "-" + strconv.Itoa(n)
		}
		err := tx.Insert(ctx, *g)
		if !errors.Is(err, identity.ErrConflict) || strings.Contains(err.Error(), "externalId") {
			return err
		}
	}
	return fmt.Errorf("%w: displayName: other groups have the handles it gives", identity.ErrConflict)
}

var notHandle = regexp.MustCompile(`[^a-z0-9._-]+`)

// handleOf is a group's handle made of its name: lower case, other
// characters as "-", a letter or digit first, at most 40 characters.
func handleOf(name string) string {
	h := strings.Trim(notHandle.ReplaceAllString(strings.ToLower(name), "-"), "-._")
	h = strings.TrimRight(h[:min(len(h), 40)], "-._")
	if h == "" || slices.Contains(reservedHandles, h) {
		h = "group-" + h
	}
	return strings.TrimRight(h[:min(len(h), 40)], "-._")
}

// checkManaged cleans what the provider sent for a group with the members
// had: those it adds must be accounts it manages, and a member it no longer
// manages goes.
func (s *Service) checkManaged(ctx context.Context, by identity.ProvisioningAccount, m Managed, had []uuid.UUID) (Managed, error) {
	m.ExternalID = strings.TrimSpace(m.ExternalID)
	if len(m.ExternalID) > 255 {
		return Managed{}, fmt.Errorf("%w: externalId: at most 255 characters", identity.ErrInvalidInput)
	}
	// The provider's name is cleaned, never refused: it must not stop a
	// change of the members. Without anything visible the group keeps its
	// name (replace), and a new one is refused (CreateManaged).
	name, err := identity.CleanName(m.DisplayName, "")
	if err != nil {
		name = ""
	}
	m.DisplayName = name
	var distinct []uuid.UUID
	for _, id := range m.Members {
		if !slices.Contains(distinct, id) {
			distinct = append(distinct, id)
		}
	}
	if len(distinct) > MaxMembers {
		return Managed{}, fmt.Errorf("%w: members: at most %d", identity.ErrInvalidInput, MaxMembers)
	}
	kept, err := s.own(ctx, by, had)
	if err != nil {
		return Managed{}, err
	}
	m.Members = slices.DeleteFunc(distinct, func(id uuid.UUID) bool { return slices.Contains(had, id) && !slices.Contains(kept, id) })
	return m, s.ownMembers(ctx, by, m.Members)
}

// ownMembers refuses a member the provider does not manage: another
// provider's account, one it removed, or one an admin made.
func (s *Service) ownMembers(ctx context.Context, by identity.ProvisioningAccount, ids []uuid.UUID) error {
	own, err := s.own(ctx, by, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !slices.Contains(own, id) {
			return fmt.Errorf("%w: members: %s is not an account this provider manages", identity.ErrInvalidInput, id)
		}
	}
	return nil
}

// ReplaceManaged sets one of by's provider's groups to m, as a SCIM PUT
// does.
func (s *Service) ReplaceManaged(ctx context.Context, by identity.ProvisioningAccount, id uuid.UUID, m Managed) (Group, error) {
	return s.ChangeManaged(ctx, by, id, func(Managed) (Managed, error) { return m, nil })
}

// ChangeManaged sets one of by's provider's groups to what change makes of
// it as it is stored, as a SCIM PATCH does: the group stays locked from the
// read to the write, so of two changes at once neither undoes the other.
func (s *Service) ChangeManaged(
	ctx context.Context, by identity.ProvisioningAccount, id uuid.UUID, change func(Managed) (Managed, error),
) (Group, error) {
	var fields []string
	err := s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		g, err := s.lockManaged(ctx, tx, by, id)
		if err != nil {
			return err
		}
		had, err := tx.Members(ctx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		shown, err := s.own(ctx, by, had[id])
		if err != nil {
			return err
		}
		m, err := change(Managed{ExternalID: g.ExternalID, DisplayName: g.DisplayName, Members: shown})
		if err != nil {
			return err
		}
		if m, err = s.checkManaged(ctx, by, m, had[id]); err != nil {
			return err
		}
		if fields, err = s.replace(ctx, tx, g, m, had[id]); err != nil || len(fields) == 0 {
			return err
		}
		return tx.Emit(ctx, id)
	})
	if err != nil {
		return Group{}, err
	}
	if len(fields) > 0 {
		s.recordBy(ctx, by, audit.GroupUpdated, id, map[string]string{"fields": strings.Join(fields, ",")})
	}
	return s.ManagedGroup(ctx, by, id)
}

func (s *Service) lockManaged(ctx context.Context, tx Store, by identity.ProvisioningAccount, id uuid.UUID) (Group, error) {
	g, err := tx.ForUpdate(ctx, id)
	if err != nil {
		return Group{}, err
	}
	if g.ManagedBy == nil || *g.ManagedBy != by.ProviderID {
		return Group{}, identity.ErrNotFound
	}
	return g, nil
}

// replace writes what differs and names the fields.
func (s *Service) replace(ctx context.Context, tx Store, g Group, m Managed, had []uuid.UUID) ([]string, error) {
	var fields []string
	m.DisplayName = cmp.Or(m.DisplayName, g.DisplayName)
	if g.DisplayName != m.DisplayName || g.ExternalID != m.ExternalID {
		if g.DisplayName != m.DisplayName {
			fields = append(fields, "displayName")
		}
		if g.ExternalID != m.ExternalID {
			fields = append(fields, "externalId")
		}
		g.DisplayName, g.ExternalID, g.UpdatedAt = m.DisplayName, m.ExternalID, s.p.Now()
		if err := tx.Update(ctx, g); err != nil {
			return nil, err
		}
	}
	changed, err := s.replaceMembers(ctx, tx, g.ID, had, m.Members)
	if changed {
		fields = append(fields, "members")
	}
	return fields, err
}

// replaceMembers makes members the members of the group, which had others,
// and reports whether that changed any.
func (s *Service) replaceMembers(ctx context.Context, tx Store, id uuid.UUID, had, members []uuid.UUID) (bool, error) {
	changed := false
	for _, user := range had {
		if slices.Contains(members, user) {
			continue
		}
		gone, err := Part(ctx, tx, id, user)
		if err != nil {
			return false, err
		}
		changed = changed || gone
	}
	for _, user := range members {
		added, err := Join(ctx, tx, id, user, s.p.Now())
		if err != nil {
			return false, err
		}
		changed = changed || added
	}
	return changed, nil
}

// LeaveManaged takes an account out of the groups a provider manages, in
// the transaction of ctx that removes the account from the provider
// (identity's provisioning.Groups): someone who gets the address later
// does not start in the groups of who had it. The linked channels follow
// as for any removal.
func (s *Service) LeaveManaged(ctx context.Context, providerID, userID uuid.UUID) error {
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		in, err := tx.ManagedOf(ctx, providerID, userID)
		if err != nil {
			return err
		}
		p, _ := identity.PrincipalFrom(ctx)
		for _, g := range in {
			if _, err := Part(ctx, tx, g.ID, userID); err != nil {
				return err
			}
			if err := tx.Emit(ctx, g.ID); err != nil {
				return err
			}
			s.recordBy(ctx, identity.ProvisioningAccount{AccountID: p.UserID}, audit.GroupUpdated, g.ID, map[string]string{"fields": "members"})
		}
		return nil
	})
}

// DeleteManaged deletes one of by's provider's groups; its links go, as
// Delete's do.
func (s *Service) DeleteManaged(ctx context.Context, by identity.ProvisioningAccount, id uuid.UUID) error {
	err := s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if _, err := s.lockManaged(ctx, tx, by, id); err != nil {
			return err
		}
		if err := emptied(ctx, tx, id); err != nil {
			return err
		}
		if err := tx.Delete(ctx, id); err != nil {
			return err
		}
		return tx.Emit(ctx, id)
	})
	if err == nil {
		s.recordBy(ctx, by, audit.GroupDeleted, id, nil)
	}
	return err
}

func (s *Service) recordBy(ctx context.Context, by identity.ProvisioningAccount, action audit.Action, id uuid.UUID, details map[string]string) {
	p, _ := identity.PrincipalFrom(ctx)
	s.p.Audit.Record(ctx, audit.Entry{Action: action, Target: target(id), Actor: by.AccountID, KeyID: p.KeyID, Details: details})
}
