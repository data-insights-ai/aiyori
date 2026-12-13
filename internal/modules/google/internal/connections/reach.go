// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connections

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/google"
)

// Reach is a token acting as a person for one access at Google, from
// their own connection to Account, which a result names.
type Reach struct {
	Access  string
	Account string
}

// ReachFor returns a token acting as person for a: their own
// connection to account (their first that holds a, with account empty),
// which they granted and decide on; ok is false when none grants it. An
// account of theirs that does not hold a is ErrInvalidInput.
func (s *Service) ReachFor(ctx context.Context, person uuid.UUID, a google.Access, account string) (r Reach, ok bool, err error) {
	c, err := s.Connection(ctx, person, account, a)
	if errors.Is(err, google.ErrNotConnected) {
		return Reach{}, false, nil
	}
	if err != nil {
		return Reach{}, false, err
	}
	access, err := s.Access(ctx, c)
	if err != nil {
		return Reach{}, false, err
	}
	return Reach{Access: access, Account: c.Account}, true, nil
}

// ReachLike returns a token acting as person for a through the same
// account as from, never another: what was read with one is written with
// it, in the same mailbox. ok is false when that account does not grant
// a.
func (s *Service) ReachLike(ctx context.Context, from Reach, person uuid.UUID, a google.Access) (Reach, bool, error) {
	r, ok, err := s.ReachFor(ctx, person, a, from.Account)
	if errors.Is(err, google.ErrInvalidInput) {
		return Reach{}, false, nil // that account does not grant a
	}
	return r, ok, err
}

// Grants says whether one of person's own connections grants a,
// without a token.
func (s *Service) Grants(ctx context.Context, person uuid.UUID, a google.Access) (bool, error) {
	_, err := s.Connection(ctx, person, "", a)
	if errors.Is(err, google.ErrNotConnected) {
		return false, nil
	}
	return err == nil, err
}
