// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identity

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
)

// NoticeKind is what a Notice tells.
type NoticeKind string

// The notices a person gets about their account.
const (
	NoticePasskeyAdded   NoticeKind = "passkey_added"
	NoticeAPIKeyCreated  NoticeKind = "api_key_created"
	NoticeSignOnLinked   NoticeKind = "sign_on_linked"
	NoticeAddressChanged NoticeKind = "address_changed"
	// NoticeSignOnRefused goes to every admin: a provider vouched for an
	// address an account holds, and the sign-on was refused.
	NoticeSignOnRefused NoticeKind = "sign_on_refused"
	// NoticeOAuthConsented: an MCP tool was connected to a service account
	// of the person's own (docs/explanation/mcp-oauth.md); Name is the client's.
	NoticeOAuthConsented NoticeKind = "oauth_consented"
	// NoticeOAuthScopesAdded: a new consent gave a connected tool more
	// scopes, or made the person's message their yes to reading for them;
	// Name is the client's.
	NoticeOAuthScopesAdded NoticeKind = "oauth_scopes_added"
	// NoticeOwnerAccessRequested: a connected tool asks to read with the
	// person's memberships; Name is the client's.
	NoticeOwnerAccessRequested NoticeKind = "owner_access_requested"
	// NoticeOwnerAccessStanding: the person let a connected tool read with
	// their memberships until its grant ends; Name is the client's.
	NoticeOwnerAccessStanding NoticeKind = "owner_access_standing"
	// NoticeOAuthClientRegistered goes to every admin: an admin registered
	// an MCP client in advance; Name is the client's.
	NoticeOAuthClientRegistered NoticeKind = "oauth_client_registered"
	// NoticeOAuthClientChanged goes to every admin: an admin changed a
	// client registered in advance; Name is the client's.
	NoticeOAuthClientChanged NoticeKind = "oauth_client_changed"
)

// ErrNoRecipient is a notice's send that found no address to send to: the
// account was disabled or erased since. It is given up at once.
var ErrNoRecipient = errors.New("identity: the notice has no recipient")

// Notice is a mail a person must get about their account, so a way in or
// a change they did not make does not go unnoticed: written in the
// transaction of the change (Kernel.Notify), so a crash cannot lose it,
// and sent by the delivery module's worker with retries.
type Notice struct {
	ID     uuid.UUID
	UserID uuid.UUID
	Kind   NoticeKind
	// Name is the new passkey's or key's name, or the linked or
	// refused provider's.
	Name string
	// Previous is the address a provider replaced (NoticeAddressChanged),
	// which the notice goes to, or the one a refused sign-on
	// vouched for (NoticeSignOnRefused).
	Previous  string
	Attempts  int
	CreatedAt time.Time
}

// NoticeEvent is NoticeCreated of a person, for the modules alone.
func NoticeEvent(userID uuid.UUID) Event {
	return Event{Type: NoticeCreated, Topic: ServerTopic, UserID: userID}
}

// Notify writes n in tx with the event the delivery module's worker
// hears. Without a mail server it writes nothing; Unsent then audits it.
func (k Kernel) Notify(ctx context.Context, tx Store, n Notice) error {
	if k.s.accountMail == nil {
		return nil
	}
	n.ID, n.CreatedAt = uuid.NewV7(), k.Now()
	if err := tx.InsertNotice(ctx, n); err != nil {
		return fmt.Errorf("store the notice: %w", err)
	}
	return tx.Emit(ctx, NoticeEvent(n.UserID))
}

// Unsent audits, after the change committed, a notice that no mail
// server sends, so admins and an auditor see what the person was not told.
func (k Kernel) Unsent(ctx context.Context, by Principal, n Notice) {
	if k.s.accountMail == nil {
		k.Record(ctx, by, audit.AccountMailFailed, UserTarget(n.UserID), map[string]string{"mail": string(n.Kind), "reason": "no_mail_server"})
	}
}
