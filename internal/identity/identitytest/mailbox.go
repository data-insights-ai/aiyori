// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"errors"
	"sync"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

// Mailbox is identity.AccountMail that keeps each account's last recovery
// link and each address's last invitation link. The invitations' links
// go by a job (invitations.SendMails); the mailbox runs it before it is
// read, as the delivery module's worker would have by then.
type Mailbox struct {
	mu sync.Mutex
	// Fails makes every mail fail.
	Fails bool
	// Sending, when set, runs as a mail goes, before it arrives; its
	// error fails the mail. A test steps in there, or refuses one.
	Sending    func(to string) error
	recoveries map[uuid.UUID]string
	invited    map[string]string
	send       func(context.Context) error
}

// SendWith sets the job that sends the invitations' queued mails.
func (m *Mailbox) SendWith(send func(context.Context) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.send = send
}

// Deliver runs the job once and returns its error, as River would see it.
func (m *Mailbox) Deliver() error {
	m.mu.Lock()
	send := m.send
	m.mu.Unlock()
	if send == nil {
		return nil
	}
	return send(context.Background())
}

var _ identity.AccountMail = (*Mailbox)(nil)

// NewMailbox returns an empty mailbox.
func NewMailbox() *Mailbox {
	return &Mailbox{recoveries: map[uuid.UUID]string{}, invited: map[string]string{}}
}

// Invitation implements identity.AccountMail.
func (m *Mailbox) Invitation(ctx context.Context, _ uuid.UUID, to, link string, _ time.Time) error {
	if err := m.sending(to); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil { // as a mail server cut off
		return err
	}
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
	_ = m.Deliver() // a failed mail leaves no link
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.invited[to]
}

// Recovery implements identity.AccountMail.
func (m *Mailbox) Recovery(ctx context.Context, userID uuid.UUID, link string, _ time.Time) error {
	if err := m.sending(userID.String()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil { // as a mail server cut off
		return err
	}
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
	_ = m.Deliver() // a failed mail leaves no link
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.recoveries[userID]
}

// sending runs Sending outside the lock, so it may read the mailbox.
func (m *Mailbox) sending(to string) error {
	m.mu.Lock()
	sending := m.Sending
	m.mu.Unlock()
	if sending == nil {
		return nil
	}
	return sending(to)
}

// InviteMailAttempts is how often the job tries an invitation's mail in a
// test: invitations.MailPolicy's.
var InviteMailAttempts = invitations.MailPolicy.MaxRetries + 1
