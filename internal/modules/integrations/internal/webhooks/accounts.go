// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// A service account's webhook sends the messages that reach the account
// (reached.go) to its tool. It is managed as the account's API keys are
// (identity's serviceaccounts): a person's own account only by its owner,
// so it serves nobody else's tool, the workspace's only by an admin; an
// admin reads and deletes any.

// managedAccount is a service account the caller manages the webhook of.
type managedAccount struct {
	caller  identity.Principal
	account identity.User
}

// manageAccount checks that the caller may read and delete the webhook of
// the service account accountID (an admin, or its owner) or, with change,
// set it: the owner of a person's account, an admin for the workspace's,
// while the account is enabled and no integration's, from a fresh browser
// session and as the workspace lets the owner create one
// (Accounts.MayChangeWebhook). Any other account, and a workflow's, which
// identity does not give as a service account, is
// ErrNotFound, so nobody learns of an account they do not manage.
func (s *Service) manageAccount(ctx context.Context, accountID uuid.UUID, change bool) (managedAccount, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return managedAccount{}, err
	}
	account, err := s.Accounts.ServiceAccount(ctx, accountID)
	if errors.Is(err, identity.ErrNotFound) {
		return managedAccount{}, integrations.ErrNotFound
	}
	if err != nil {
		return managedAccount{}, err
	}
	owned := account.OwnerID != nil
	mine := owned && *account.OwnerID == p.UserID
	switch {
	case !mine && !p.ActsAsAdmin():
		return managedAccount{}, integrations.ErrNotFound
	case !change:
		return managedAccount{caller: p, account: account}, nil
	case owned && !mine:
		return managedAccount{}, fmt.Errorf("%w: only its owner sets the webhook of a person's service account", integrations.ErrForbidden)
	case account.Disabled:
		return managedAccount{}, fmt.Errorf("%w: the service account is disabled", integrations.ErrConflict)
	}
	// Where the account's messages go is changed as a key is issued: a
	// tool with any key of the owner's does not redirect them.
	if err := s.Accounts.MayChangeWebhook(ctx, accountID); err != nil {
		return managedAccount{}, err
	}
	bot, err := s.Store.IsIntegrationAccount(ctx, accountID)
	if err != nil {
		return managedAccount{}, err
	}
	if bot {
		return managedAccount{}, fmt.Errorf("%w: the account is an integration's, whose webhook is its own", integrations.ErrConflict)
	}
	return managedAccount{caller: p, account: account}, nil
}

// AccountWebhook is a service account's webhook; ErrNotFound when it has
// none.
func (s *Service) AccountWebhook(ctx context.Context, accountID uuid.UUID) (integrations.Integration, error) {
	if _, err := s.manageAccount(ctx, accountID, false); err != nil {
		return integrations.Integration{}, err
	}
	return s.Store.AccountWebhookOf(ctx, accountID)
}

// SetAccountWebhook creates a service account's webhook, with its secret
// shown once (created true), or gives the one it has a new URL and keeps
// its secret. The URL is privileged when an admin sets it, which is only
// the workspace's account's. bearer sets, replaces ("" removes) or, nil,
// keeps its bearer token (integrations.ChangeBearer), under the same
// rules as the URL.
func (s *Service) SetAccountWebhook(ctx context.Context, accountID uuid.UUID, rawURL string, bearer *string) (integrations.Issued, bool, error) {
	m, err := s.manageAccount(ctx, accountID, true)
	if err != nil {
		return integrations.Issued{}, false, err
	}
	if err := s.RefuseInDemo("a service account's webhook"); err != nil {
		return integrations.Issued{}, false, err
	}
	u, err := integrations.CheckURL("url", rawURL)
	if err != nil {
		return integrations.Issued{}, false, err
	}
	privileged := m.caller.ActsAsAdmin()
	if err := s.CheckTarget(ctx, "url", u, privileged); err != nil {
		return integrations.Issued{}, false, err
	}
	i, err := s.Store.AccountWebhookOf(ctx, accountID)
	switch {
	case err == nil:
		old := i.URL
		i.URL, i.Privileged = u, privileged
		changed, err := s.ChangeBearer(ctx, &i, old, bearer)
		if err != nil {
			return integrations.Issued{}, false, err
		}
		if err := s.Update(ctx, integrations.AccountWebhookEvent(m.account), i); err != nil {
			return integrations.Issued{}, false, err
		}
		s.RecordChange(ctx, audit.WebhookUpdated, i, changed)
		return integrations.Issued{Integration: i}, false, nil
	case !errors.Is(err, integrations.ErrNotFound):
		return integrations.Issued{}, false, err
	}
	i = integrations.Integration{
		ID: uuid.NewV7(), Kind: integrations.KindAccount, Name: webhookName(m.account.DisplayName), AccountID: accountID,
		URL: u, Privileged: privileged, CreatedBy: m.caller.UserID, CreatedAt: s.Now(),
	}
	if _, err := s.ChangeBearer(ctx, &i, u, bearer); err != nil {
		return integrations.Issued{}, false, err
	}
	issued, err := s.Issue(&i)
	if err != nil {
		return integrations.Issued{}, false, err
	}
	// With a webhook the account may turn external: everyone's badges and
	// mention lists refetch it.
	err = s.Emit(ctx, integrations.AccountWebhookEvent(m.account), func(ctx context.Context, tx integrations.Store) error {
		if err := tx.InsertIntegration(ctx, i); err != nil {
			return err
		}
		return tx.Emit(ctx, integrations.RuntimeEvent(accountID))
	})
	if err != nil {
		return integrations.Issued{}, false, err
	}
	s.RecordChange(ctx, audit.WebhookCreated, i, integrations.BearerOf(i))
	return issued, true, nil
}

// webhookName is the account's name as an integration's name is kept, at
// most 80 characters; the webhook shows under its account, so the name is
// only the log's.
func webhookName(displayName string) string {
	if displayName == "" {
		return "service account"
	}
	if r := []rune(displayName); len(r) > 80 {
		return string(r[:80])
	}
	return displayName
}

// RotateAccountWebhookSecret replaces a service account's webhook's
// signing secret; who sets the webhook rotates it.
func (s *Service) RotateAccountWebhookSecret(ctx context.Context, accountID uuid.UUID) (integrations.Issued, error) {
	if _, err := s.manageAccount(ctx, accountID, true); err != nil {
		return integrations.Issued{}, err
	}
	i, err := s.Store.AccountWebhookOf(ctx, accountID)
	if err != nil {
		return integrations.Issued{}, err
	}
	issued, err := s.Issue(&i)
	if err != nil {
		return integrations.Issued{}, err
	}
	if err := s.Store.UpdateSecret(ctx, i.ID, i.TokenHash, i.SecretSalt); err != nil {
		return integrations.Issued{}, err
	}
	s.RecordIntegration(ctx, audit.WebhookSecretRotated, i)
	return issued, nil
}

// DeleteAccountWebhook deletes a service account's webhook and its
// delivery log; the account stays as it is.
func (s *Service) DeleteAccountWebhook(ctx context.Context, accountID uuid.UUID) error {
	m, err := s.manageAccount(ctx, accountID, false)
	if err != nil {
		return err
	}
	i, err := s.Store.AccountWebhookOf(ctx, accountID)
	if err != nil {
		return err
	}
	err = s.Emit(ctx, integrations.AccountWebhookEvent(m.account), func(ctx context.Context, tx integrations.Store) error {
		if err := tx.DeleteIntegration(ctx, i.ID); err != nil {
			return err
		}
		return tx.Emit(ctx, integrations.RuntimeEvent(accountID))
	})
	if err != nil {
		return err
	}
	// Without its webhook the agent's runtime is none: its open calls
	// where it is no member close as agentUnreachable (ADR 0040).
	if err := s.Invocations.Unreachable(ctx, accountID); err != nil {
		return err
	}
	s.RecordIntegration(ctx, audit.WebhookDeleted, i)
	return nil
}

// AccountWebhookDeliveries lists a service account's webhook's delivery
// log.
func (s *Service) AccountWebhookDeliveries(ctx context.Context, accountID, before uuid.UUID, limit int) (chat.Page[integrations.Delivery], error) {
	if _, err := s.manageAccount(ctx, accountID, false); err != nil {
		return chat.Page[integrations.Delivery]{}, err
	}
	i, err := s.Store.AccountWebhookOf(ctx, accountID)
	if err != nil {
		return chat.Page[integrations.Delivery]{}, err
	}
	return s.Deliveries(ctx, i.ID, before, limit)
}
