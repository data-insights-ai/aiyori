// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package compliancetest

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// EraseVisitor implements compliance.Chats.
func (m *Modules) EraseVisitor(context.Context, uuid.UUID) error { return m.call("chat visitor") }

// Demo implements compliance.Accounts: DemoMode.
func (m *Modules) Demo() bool { return m.DemoMode }

// ForgetDemoVisitor implements compliance.Accounts.
func (m *Modules) ForgetDemoVisitor(context.Context, uuid.UUID) error {
	return m.call("forget visitor")
}

// VisitorTrace implements compliance.Chats: Trace.
func (m *Modules) VisitorTrace(context.Context, uuid.UUID) (records.VisitorTrace, error) {
	return m.Trace, m.call("chat trace")
}

// PruneChanges implements compliance.Chats.
func (m *Modules) PruneChanges(context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.PrunedChanges, m.Fail["chat changes"]
}

// ReleaseUnheld implements compliance.Chats.
func (m *Modules) ReleaseUnheld(context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Released, m.Fail["chat release"]
}

// HeldOf implements compliance.Chats.
func (m *Modules) HeldOf(context.Context, uuid.UUID, chat.Held) (records.HeldCounts, error) {
	return m.Held, nil
}

// Hold is a compliance.Hold with fixed holds, Custodian of which keep a
// custodian's record.
type Hold struct {
	Now       chat.Held
	Custodian int
}

// Held implements compliance.Hold.
func (h Hold) Held(context.Context) (chat.Held, error) { return h.Now, nil }

// CustodianIn implements compliance.Hold.
func (h Hold) CustodianIn(context.Context, uuid.UUID) (int, error) { return h.Custodian, nil }
