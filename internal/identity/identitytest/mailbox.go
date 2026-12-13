// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"errors"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Mailbox is identity.AccountMail that keeps each account's last recovery
// link and each address's last invitation link.
type Mailbox struct {
	mu sync.Mutex
	// Fails makes every mail fail.
	Fails      bool
	recoveries map[uuid.UUID]string
	invited    map[string]string
}

var _ identity.AccountMail = (*Mailbox)(nil)

// NewMailbox returns an empty mailbox.
func NewMailbox() *Mailbox {
	return &Mailbox{recoveries: map[uuid.UUID]string{}, invited: map[string]string{}}
}

// Invitation implements identity.AccountMail.
func (m *Mailbox) Invitation(_ context.Context, _ uuid.UUID, to, link string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fails {
		return errors.New("identitytest: the mail server refused")
	}
	m.invited[to] = link
	return nil
}

// InvitationLink is the last invitation link mailed to the address, ""
// for none.
func (m *Mailbox) InvitationLink(to string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.invited[to]
}

// Recovery implements identity.AccountMail.
func (m *Mailbox) Recovery(_ context.Context, userID uuid.UUID, link string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fails {
		return errors.New("identitytest: the mail server refused")
	}
	m.recoveries[userID] = link
	return nil
}

// RecoveryLink is the last recovery link mailed to the account, "" for
// none.
func (m *Mailbox) RecoveryLink(userID uuid.UUID) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.recoveries[userID]
}
