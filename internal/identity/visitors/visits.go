// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package visitors

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"math/big"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
	"github.com/data-insights-ai/aiyori/internal/identity/sessions"
)

// demoVisitKey is the rate limit key of the visits from one address.
const demoVisitKey = "demo-visit:"

// visitorNames are the parts of a visitor's made-up name, per language:
// first names and nature words, so no name is meant as a real person's.
var visitorNames = map[string][2][]string{
	"en": {{"Robin", "Casey", "Avery", "Quinn", "Rowan", "Sky", "Morgan", "Reese"}, {"Meadow", "Brook", "Hill", "Stone", "Vale", "Field", "Heath", "Glen"}},
	"de": {{"Mira", "Jona", "Lenja", "Tilo", "Ronja", "Finn", "Ida", "Malte"}, {"Feld", "Bach", "Wiese", "Berg", "Hain", "Tal", "Au", "Moos"}},
	"es": {{"Lucía", "Mateo", "Alba", "Iker", "Noa", "Bruno", "Vera", "Leo"}, {"Prado", "Río", "Monte", "Vega", "Sierra", "Valle", "Loma", "Arroyo"}},
}

// StartDemoVisit creates a one-time visitor account, a member with a
// made-up name in the demo's language, and signs it in: one click, no
// passkey. Each client address starts at most DemoSettings.PerAddress
// visits and at most MaxVisitors exist at once (identity.ErrRateLimited). The
// visit ends with its session, and the api then erases everything the
// visitor did (EndedDemoVisitors). identity.ErrNotFound outside demo mode.
func (s *Service) StartDemoVisit(ctx context.Context, userAgent string) (identity.SignedIn, error) {
	if !s.kernel.Demo() {
		return identity.SignedIn{}, identity.ErrNotFound
	}
	address := identity.ClientKey(ctx)
	if err := identity.Allow(ctx, s.kernel.DemoSettings().PerAddress, demoVisitKey+address); err != nil {
		return identity.SignedIn{}, err
	}
	user, err := s.newVisitor()
	if err != nil {
		return identity.SignedIn{}, err
	}
	var signedIn identity.SignedIn
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.LockDemoAccounts(ctx); err != nil {
			return fmt.Errorf("lock demo accounts: %w", err)
		}
		n, err := tx.CountDemoVisitors(ctx)
		switch {
		case err != nil:
			return fmt.Errorf("count visitors: %w", err)
		case n >= s.kernel.DemoSettings().MaxVisitors:
			return fmt.Errorf("%w: the demo has as many visitors as it takes", identity.ErrRateLimited)
		}
		if err := accounts.Insert(ctx, tx, user); err != nil {
			return err
		}
		if err := tx.AddDemoAccount(ctx, user.ID, identity.DemoVisitor, s.kernel.Now()); err != nil {
			return fmt.Errorf("mark visitor: %w", err)
		}
		signedIn, err = sessions.Start(ctx, s.kernel, tx, user, identity.Session{UserAgent: userAgent}, sessions.Held(ctx))
		return err
	})
	if err == nil {
		sessions.EndReplaced(ctx, s.kernel, signedIn)
	}
	return signedIn, err
}

// newVisitor is a visitor's account: a made-up name and an address that
// can never receive mail (.invalid).
func (s *Service) newVisitor() (identity.User, error) {
	names, ok := visitorNames[s.kernel.DemoSettings().Language]
	if !ok {
		names = visitorNames["en"]
	}
	first, err := pick(names[0])
	if err != nil {
		return identity.User{}, err
	}
	last, err := pick(names[1])
	if err != nil {
		return identity.User{}, err
	}
	raw := make([]byte, 40)
	if _, err := io.ReadFull(s.kernel.Random(), raw); err != nil {
		return identity.User{}, fmt.Errorf("random visitor: %w", err)
	}
	return identity.User{
		ID: uuid.New(), Kind: identity.KindPerson, Email: "visitor-" + hex.EncodeToString(raw[:8]) + "@demo.invalid",
		DisplayName: first + " " + last, Role: identity.RoleMember, Handle: raw[8:], CreatedAt: s.kernel.Now(),
	}, nil
}

func pick(from []string) (string, error) {
	i, err := rand.Int(rand.Reader, big.NewInt(int64(len(from))))
	if err != nil {
		return "", fmt.Errorf("random name: %w", err)
	}
	return from[i.Int64()], nil
}

// EndedDemoVisitors lists the visitors without a session that still
// signs in: signed out, revoked, expired or idle. The api erases each
// (compliance's EraseVisitor); nil outside demo mode. It checks no caller.
func (s *Service) EndedDemoVisitors(ctx context.Context) ([]uuid.UUID, error) {
	if !s.kernel.Demo() {
		return nil, nil
	}
	now := s.kernel.Now()
	return s.store.EndedDemoVisitors(ctx, now, now.Add(-s.kernel.Settings().IdleTimeout))
}

// ForgetDemoVisitor removes what identity still keeps of an erased
// visitor: the groups it created and its account itself. Only a visitor
// whose account was erased (EraseAccount) goes; anything else stays. It
// checks no caller.
func (s *Service) ForgetDemoVisitor(ctx context.Context, userID uuid.UUID) error {
	if !s.kernel.Demo() {
		return identity.ErrNotFound
	}
	return s.store.ForgetDemoVisitor(ctx, userID)
}
