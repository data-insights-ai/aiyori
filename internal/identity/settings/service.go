// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package settings is how admins change the workspace's settings. It is a
// part of identity's core on its Kernel; reading the settings stays in the
// root, which registration and every module read them through.
package settings

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store is identity's store with the changing of the workspace.
// internal/identity/postgres implements it.
type Store interface {
	identity.Store
	// UpdateWorkspace stores every setting of w but the logo.
	UpdateWorkspace(ctx context.Context, w identity.Workspace) error
	// WorkspaceForUpdate is Workspace, locked until the transaction ends.
	WorkspaceForUpdate(ctx context.Context) (identity.Workspace, error)
	// RevokeOpenInvites revokes the pending invitations whose issuing
	// needed no admin (Invite.AdminOnly false), but those whose issuer is
	// an enabled admin now.
	RevokeOpenInvites(ctx context.Context, at time.Time) error
}

// Service changes the workspace's settings.
type Service struct {
	kernel identity.Kernel
	store  Store
}

// New changes the settings on core's Kernel and store, the core's store
// with the part's port.
func New(core *identity.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}

// UpdateWorkspace changes the settings change names; only admins may.
// Every change is audited with the names of the fields it changed.
func (s *Service) UpdateWorkspace(ctx context.Context, c Change) (identity.Workspace, error) {
	p, err := s.kernel.RequireAdmin(ctx)
	if err != nil {
		return identity.Workspace{}, err
	}
	var w, was identity.Workspace
	var fields []string
	// The row stays locked from reading to writing, so concurrent changes
	// of different fields all hold.
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if was, err = tx.WorkspaceForUpdate(ctx); err != nil {
			return fmt.Errorf("read the workspace: %w", err)
		}
		w = was
		if fields, err = c.apply(&w, s.kernel.Settings().Limits); err != nil || len(fields) == 0 {
			return err
		}
		w.UpdatedAt = s.kernel.Now()
		if err := tx.UpdateWorkspace(ctx, w); err != nil {
			return fmt.Errorf("store the workspace: %w", err)
		}
		if err := s.tightened(ctx, tx, was, w); err != nil {
			return err
		}
		// Reading for the owner switched off ends every delegation, so
		// switching it on again lends nothing anyone lent before.
		if was.MCPOwnerReading && !w.MCPOwnerReading {
			if err := tx.EndAllOwnerAccess(ctx, w.UpdatedAt); err != nil {
				return fmt.Errorf("end owner reading: %w", err)
			}
		}
		return tx.Emit(ctx, identity.WorkspaceEvent())
	})
	if err != nil || len(fields) == 0 {
		return w.Within(s.kernel.Settings().Limits), err
	}
	details := map[string]string{"fields": strings.Join(fields, ",")}
	if was.Invitations != w.Invitations {
		details["invitations"] = string(was.Invitations) + "->" + string(w.Invitations)
	}
	s.kernel.Record(ctx, p, audit.WorkspaceUpdated, identity.WorkspaceTarget, details)
	return w.Within(s.kernel.Settings().Limits), nil
}

// tightened revokes the pending invitations members issued once only
// admins may invite: the rule holds for what was issued under the old one.
// Admins' own invitations stay.
func (s *Service) tightened(ctx context.Context, tx Store, was, now identity.Workspace) error {
	if was.Invitations == identity.WhoAdmins || now.Invitations != identity.WhoAdmins {
		return nil
	}
	if err := tx.RevokeOpenInvites(ctx, s.kernel.Now()); err != nil {
		return fmt.Errorf("revoke invitations: %w", err)
	}
	return nil
}
