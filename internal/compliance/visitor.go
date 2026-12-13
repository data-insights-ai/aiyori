// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliance

import (
	"context"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// EraseVisitor erases a demo visitor whose visit ended: an account's
// deletion (DeleteAccount's pipeline) recorded as a visitor's. Identity
// ends the account first; then, while the messages and the ids still name
// the visitor, every part removes its traces (module.Personal.Traces:
// the channel entries and event rules of its messages and channels, the
// summaries of every channel it touched); then the account's deletion
// steps, what chat keeps of people (Chats.EraseVisitor) and the account
// itself. The sweep finishes one that stopped half way with the same
// stages, and a run on an account gone already does nothing. Nothing is
// audited: a demo instance keeps no audit log. It checks no caller; the
// demo module's visit sweep runs it, and only in demo mode
// (ErrNotFound otherwise).
func (s *Service) EraseVisitor(ctx context.Context, userID uuid.UUID) error {
	if !s.deps.Accounts.Demo() {
		return identity.ErrNotFound
	}
	e, err := s.beginErasure(ctx, userID, true)
	if err != nil {
		return err
	}
	if ended, err := s.eraseIdentity(ctx, e); !ended {
		return err
	}
	return s.eraseRest(ctx, e)
}

// errNoVisitors refuses to finish a visitor's erasure on an instance that
// left demo mode, which keeps its visitors' chat and accounts.
var errNoVisitors = fmt.Errorf("%w: a demo visitor's erasure needs DEMO_MODE", identity.ErrNotFound)

// eraseTraces asks chat what its erasure will remove of the visitor and
// has every part remove what it keeps of those messages and channels,
// which would otherwise outlive them.
func (s *Service) eraseTraces(ctx context.Context, e Erasure) (records.VisitorTrace, error) {
	if !s.deps.Accounts.Demo() {
		return records.VisitorTrace{}, errNoVisitors
	}
	trace, err := s.deps.Chats.VisitorTrace(ctx, e.UserID)
	if err != nil {
		return trace, err
	}
	for _, part := range s.deps.Parts {
		if part.Traces == nil {
			continue
		}
		if err := part.Traces(ctx, module.Erasure{Person: e.UserID, Visitor: true, Trace: trace, Kept: e.Kept[part.Module]}); err != nil {
			return trace, fmt.Errorf("erase the visitor's traces in %s: %w", part.Module, err)
		}
	}
	return trace, nil
}

// forgetVisitor removes what chat keeps of the visitor and then the
// account itself.
func (s *Service) forgetVisitor(ctx context.Context, userID uuid.UUID) error {
	if !s.deps.Accounts.Demo() {
		return errNoVisitors
	}
	if err := s.deps.Chats.EraseVisitor(ctx, userID); err != nil {
		return err
	}
	return s.deps.Accounts.ForgetDemoVisitor(ctx, userID)
}
