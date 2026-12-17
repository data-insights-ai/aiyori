// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package postgres

import (
	"cmp"
	"context"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/pictures"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres/gen"
)

// The store implements the pictures' port.
var _ pictures.Store = (*Store)(nil)

// Workspace implements identity.Store.
func (s *Store) Workspace(ctx context.Context) (identity.Workspace, error) {
	w, err := s.q(ctx).Workspace(ctx)
	return toWorkspace(w, err)
}

// WorkspaceForUpdate implements identity.Store.
func (s *Store) WorkspaceForUpdate(ctx context.Context) (identity.Workspace, error) {
	w, err := s.q(ctx).WorkspaceForUpdate(ctx)
	return toWorkspace(gen.WorkspaceRow(w), err)
}

// RevokeOpenInvites implements identity.Store.
func (s *Store) RevokeOpenInvites(ctx context.Context, at time.Time) error {
	return s.q(ctx).RevokeOpenInvites(ctx, &at)
}

// LockAdmins implements identity.Store.
func (s *Store) LockAdmins(ctx context.Context) ([]uuid.UUID, error) {
	return s.q(ctx).LockAdmins(ctx)
}

func toWorkspace(w gen.WorkspaceRow, err error) (identity.Workspace, error) {
	if err != nil {
		return identity.Workspace{}, notFound(err)
	}
	return identity.Workspace{
		Name: w.Name, DefaultLanguage: w.DefaultLanguage, TimeZone: w.TimeZone,
		ChannelCreation: identity.Who(w.ChannelCreation), GroupCreation: identity.Who(w.GroupCreation), Invitations: identity.Who(w.Invitations),
		EmojiCreation:          identity.Who(w.EmojiCreation),
		ServiceAccountCreation: identity.Who(w.ServiceAccountCreation),
		NotifyAllMembers:       int(w.NotifyAllMembers),
		EditWindowMinutes:      int(w.EditWindowMinutes), DeleteWindowMinutes: int(w.DeleteWindowMinutes),
		MaxUploadSize: w.MaxUploadSize, MaxAttachments: int(w.MaxAttachments), LinkPreviews: w.LinkPreviews,
		EncryptedChannels: w.EncryptedChannels,
		MCPOAuth:          identity.MCPOAuth(w.McpOauth), MCPOAuthHosts: w.McpOauthHosts, MCPOwnerReading: w.McpOwnerReading,
		DefaultAutonomy: identity.Autonomy(w.DefaultAutonomy), AutonomyHeld: w.AutonomyHeld,
		PollOptions: int(w.PollOptions), PollCreation: identity.Who(w.PollCreation),
		LogoUpdatedAt: w.LogoUpdatedAt, UpdatedAt: w.UpdatedAt,
	}, nil
}

// UpdateWorkspace implements identity.Store. The service checked the
// numbers, which the table bounds again.
func (s *Store) UpdateWorkspace(ctx context.Context, w identity.Workspace) error {
	return s.q(ctx).UpdateWorkspace(ctx, gen.UpdateWorkspaceParams{
		Name: w.Name, DefaultLanguage: w.DefaultLanguage, TimeZone: w.TimeZone,
		ChannelCreation: string(w.ChannelCreation), GroupCreation: string(w.GroupCreation), Invitations: string(w.Invitations),
		EmojiCreation:          string(w.EmojiCreation),
		ServiceAccountCreation: string(w.ServiceAccountCreation),
		EditWindowMinutes:      safecast.IntToInt32(w.EditWindowMinutes), DeleteWindowMinutes: safecast.IntToInt32(w.DeleteWindowMinutes),
		MaxUploadSize: w.MaxUploadSize, MaxAttachments: safecast.IntToInt32(w.MaxAttachments),
		NotifyAllMembers:  safecast.IntToInt32(w.NotifyAllMembers),
		LinkPreviews:      w.LinkPreviews,
		EncryptedChannels: w.EncryptedChannels,
		McpOauth:          string(w.MCPOAuth), McpOauthHosts: w.MCPOAuthHosts, McpOwnerReading: w.MCPOwnerReading,
		DefaultAutonomy: string(cmp.Or(w.DefaultAutonomy, identity.AutonomyAct)), AutonomyHeld: w.AutonomyHeld,
		PollOptions: safecast.IntToInt32(w.PollOptions), PollCreation: string(w.PollCreation),
		UpdatedAt: w.UpdatedAt,
	})
}

// WorkspaceLogo implements identity.Store.
func (s *Store) WorkspaceLogo(ctx context.Context) (pictures.Logo, error) {
	l, err := s.q(ctx).WorkspaceLogo(ctx)
	if err != nil {
		return pictures.Logo{}, notFound(err)
	}
	var at time.Time
	if l.LogoUpdatedAt != nil {
		at = *l.LogoUpdatedAt
	}
	return pictures.Logo{PNG: l.Logo, UpdatedAt: at}, nil
}

// SetWorkspaceLogo implements identity.Store.
func (s *Store) SetWorkspaceLogo(ctx context.Context, l pictures.Logo) error {
	params := gen.SetWorkspaceLogoParams{}
	if l.PNG != nil {
		params = gen.SetWorkspaceLogoParams{Logo: l.PNG, LogoUpdatedAt: new(l.UpdatedAt)}
	}
	return s.q(ctx).SetWorkspaceLogo(ctx, params)
}

// MembersAt implements identity.Store.
func (s *Store) MembersAt(ctx context.Context, at []time.Time) ([]int, error) {
	rows, err := s.q(ctx).MembersAt(ctx, at)
	if err != nil {
		return nil, err
	}
	// The query orders by instant; give the counts in the caller's order,
	// matched by microsecond, the database's precision.
	counts := make(map[int64]int, len(rows))
	for _, r := range rows {
		counts[r.At.UnixMicro()] = int(r.Members)
	}
	out := make([]int, len(at))
	for i, t := range at {
		out[i] = counts[t.UnixMicro()]
	}
	return out, nil
}

// SetUserRole implements identity.Store.
func (s *Store) SetUserRole(ctx context.Context, id uuid.UUID, role identity.Role) error {
	rows, err := s.q(ctx).SetUserRole(ctx, gen.SetUserRoleParams{ID: id, Role: string(role)})
	return one(rows, err, identity.ErrNotFound)
}
