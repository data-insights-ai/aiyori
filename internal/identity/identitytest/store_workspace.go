// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
)

// The store implements the pictures' port.
var _ pictures.Store = (*Store)(nil)

// DefaultWorkspace is the workspace a new database has (the identity
// migration's row).
func DefaultWorkspace() identity.Workspace {
	return identity.Workspace{
		Name: "Aiyori", DefaultLanguage: "en", TimeZone: "UTC",
		ChannelCreation: identity.WhoEveryone, GroupCreation: identity.WhoAdmins, Invitations: identity.WhoAdmins,
		EmojiCreation: identity.WhoEveryone, ServiceAccountCreation: identity.WhoEveryone, NotifyAllMembers: 20,
		LinkPreviews: true,
		MCPOAuth:     identity.MCPOAuthOn, MCPOwnerReading: true, DefaultAutonomy: identity.AutonomyAct,
		PollOptions: identity.MaxPollOptions, PollCreation: identity.WhoEveryone,
	}
}

// Workspace implements identity.Store.
func (s *Store) Workspace(context.Context) (identity.Workspace, error) {
	defer s.lock()()
	return s.data.workspace, nil
}

// WorkspaceForUpdate implements identity.Store; the fake's lock is its
// mutex, so it is Workspace.
func (s *Store) WorkspaceForUpdate(ctx context.Context) (identity.Workspace, error) {
	return s.Workspace(ctx)
}

// RevokeOpenInvites implements identity.Store.
func (s *Store) RevokeOpenInvites(_ context.Context, at time.Time) error {
	s.mu.Lock()
	admins := map[uuid.UUID]bool{}
	for _, u := range s.data.users {
		admins[u.ID] = u.Role == identity.RoleAdmin && !u.Disabled
	}
	s.mu.Unlock()
	s.revoke(at, func(i identity.Invite) bool { return !i.AdminOnly && (i.CreatedBy == nil || !admins[*i.CreatedBy]) })
	return nil
}

// LockAdmins implements identity.Store.
func (s *Store) LockAdmins(context.Context) ([]uuid.UUID, error) {
	s.trace("LockAdmins")
	defer s.lock()()
	var ids []uuid.UUID
	for _, u := range s.data.users {
		if u.Role == identity.RoleAdmin && u.Kind == identity.KindPerson && !u.Disabled {
			ids = append(ids, u.ID)
		}
	}
	return ids, nil
}

// UpdateWorkspace implements identity.Store.
func (s *Store) UpdateWorkspace(_ context.Context, w identity.Workspace) error {
	defer s.lock()()
	w.LogoUpdatedAt = s.data.workspace.LogoUpdatedAt
	s.data.workspace = w
	return nil
}

// WorkspaceLogo implements identity.Store.
func (s *Store) WorkspaceLogo(context.Context) (pictures.Logo, error) {
	defer s.lock()()
	return found(s.data.logo, s.data.logo.PNG != nil)
}

// SetWorkspaceLogo implements identity.Store.
func (s *Store) SetWorkspaceLogo(_ context.Context, l pictures.Logo) error {
	defer s.lock()()
	s.data.logo = l
	s.data.workspace.LogoUpdatedAt = nil
	if l.PNG != nil {
		s.data.workspace.LogoUpdatedAt = new(l.UpdatedAt)
	}
	return nil
}

// MembersAt implements identity.Store.
func (s *Store) MembersAt(_ context.Context, at []time.Time) ([]int, error) {
	defer s.lock()()
	out := make([]int, len(at))
	for i, t := range at {
		for _, u := range s.data.users {
			if u.Kind == identity.KindPerson && u.CreatedAt.Before(t) && (!u.Disabled || !s.data.disabledAt[u.ID].Before(t)) {
				out[i]++
			}
		}
	}
	return out, nil
}

// SetUserRole implements identity.Store.
func (s *Store) SetUserRole(_ context.Context, id uuid.UUID, role identity.Role) error {
	defer s.lock()()
	u, ok := s.data.users[id]
	if !ok || u.Kind != identity.KindPerson {
		return identity.ErrNotFound
	}
	u.Role = role
	s.data.users[id] = u
	return nil
}

// Limits are upload bounds for tests' identity.Settings, the size of
// chat's.
var Limits = identity.Limits{MaxUploadSize: 25 << 20, MaxAttachments: 10}
