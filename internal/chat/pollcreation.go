// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat

import (
	"context"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// pollsForKey marks a context whose polls are posted for another person.
type pollsForKey struct{}

// PollsFor marks ctx so that the workspace's rule on who creates polls
// (PollCreation) is checked for owner, not for the caller: a workflow's
// account posts the polls of its owner, whose rights decide (ADR 0037,
// "Identity"). Only that rule moves to owner; whether the caller may post
// in the place stays the caller's. Only code in the process sets it: no
// request carries it.
func PollsFor(ctx context.Context, owner identity.Principal) context.Context {
	return context.WithValue(ctx, pollsForKey{}, owner)
}

// PollCreator is whom the rule on creating polls is checked for: the owner
// ctx was marked for (PollsFor), else the caller.
func PollCreator(ctx context.Context) (identity.Principal, error) {
	if owner, ok := ctx.Value(pollsForKey{}).(identity.Principal); ok {
		return owner, nil
	}
	return identity.PrincipalFrom(ctx)
}

// MayCreatePolls is nil when the workspace's rules let the poll creator of
// ctx (PollCreator) post polls where they may post, ErrForbidden
// otherwise.
func (s *Service) MayCreatePolls(ctx context.Context) error {
	return s.Kernel().MayCreatePolls(ctx)
}

// MayCreatePolls is Service.MayCreatePolls, for chat's parts.
func (k Kernel) MayCreatePolls(ctx context.Context) error {
	creator, err := PollCreator(ctx)
	if err != nil {
		return err
	}
	rules, err := k.Rules(ctx)
	if err != nil {
		return err
	}
	if rules.PollCreation != "" && !rules.PollCreation.Allows(creator) {
		return fmt.Errorf("%w: only admins create polls here", ErrForbidden)
	}
	return nil
}
