// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauth

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/keys"
)

// widen adds to the person's grant for the client the scopes a new
// consent grants on top, with the request's code in the same transaction:
// a grant only grows by consent, and the person is mailed when it does,
// or when their message becomes their yes to reading for them.
func (s *Service) widen(
	ctx context.Context, p identity.Principal, account identity.User, key identity.APIKey, a Approval,
	approve func(context.Context, Store, identity.APIKey, bool, bool) error, details map[string]string,
) (identity.APIKey, error) {
	if a.Channels != nil || a.ExpiresAt != nil {
		return identity.APIKey{}, fmt.Errorf("%w: channels, expiresAt: the account's grant for this client keeps its own", identity.ErrInvalidInput)
	}
	yes := key.OwnerMessageYes
	if a.MessageIsYes != nil {
		yes = *a.MessageIsYes
	}
	added := slices.DeleteFunc(slices.Clone(a.Scopes), func(scope string) bool { return slices.Contains(key.Scopes, scope) })
	for _, scope := range added {
		if !s.kernel.Settings().MayCarry(scope, account.Role) {
			return identity.APIKey{}, fmt.Errorf("%w: scopes: the account may not carry %q", identity.ErrInvalidInput, scope)
		}
	}
	key.Scopes = slices.Sorted(slices.Values(append(slices.Clone(key.Scopes), added...)))
	err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if len(added) > 0 {
			if err := tx.SetGrantScopes(ctx, key.ID, key.Scopes); err != nil {
				return err
			}
		}
		if err := approve(ctx, tx, key, yes, len(added) > 0 || yes && !key.OwnerMessageYes); err != nil {
			return err
		}
		return keys.Changed(ctx, tx, p, account.ID)
	})
	if err != nil {
		return identity.APIKey{}, err
	}
	details["scopes"], details["added"] = strings.Join(key.Scopes, ","), strings.Join(added, ",")
	return key, nil
}
