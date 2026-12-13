// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package notify

import (
	"context"
	"fmt"
	"reflect"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Kernel is what notify's parts (internal/notify/<part>) build on: the
// core's store, clock and ports. Only the parts take it
// (internal/checks, kernel_test.go); everyone else calls the services.
type Kernel struct{ s *Service }

// Kernel is s's kernel, for its parts.
func (s *Service) Kernel() Kernel { return Kernel{s} }

// Store is the core's store.
func (k Kernel) Store() Store { return k.s.store }

// Now is the core's clock.
func (k Kernel) Now() time.Time { return k.s.now() }

// Conversations answers who may hear of a conversation.
func (k Kernel) Conversations() Conversations { return k.s.conversations }

// Delivery is the push and digest module's view of a person, or none.
func (k Kernel) Delivery() Delivery { return k.s.delivery }

// PruneBatch is how many notifications one delete removes at most.
func (k Kernel) PruneBatch() int { return k.s.pruneBatch }

// ToolReadings is the reading of connected tools for their owners; nil
// without one.
func (k Kernel) ToolReadings() ToolReadings { return k.s.readings }

// PresenceNews tells chat's presence that userID's appearance changed
// (WithPresenceNews), if it listens.
func (k Kernel) PresenceNews(userID uuid.UUID) {
	if k.s.presenceNews != nil {
		k.s.presenceNews(userID)
	}
}

// SettingsOf returns a person's settings, the defaults when none are
// stored.
func (k Kernel) SettingsOf(ctx context.Context, userID uuid.UUID) (Settings, error) {
	all, err := k.s.store.SettingsOf(ctx, []uuid.UUID{userID})
	if err != nil {
		return Settings{}, err
	}
	return SettingsFor(all, userID), nil
}

// SettingsFor is userID's settings in all, the defaults when none are
// there.
func SettingsFor(all map[uuid.UUID]Settings, userID uuid.UUID) Settings {
	if st, ok := all[userID]; ok {
		return st
	}
	return DefaultSettings(userID)
}

// Caller is the person the context's principal names.
func Caller(ctx context.Context) (uuid.UUID, error) {
	p, err := identity.PrincipalFrom(ctx)
	return p.UserID, err
}

// InTxAs runs fn in a transaction of k's store with the store as a part's
// own port S, which the store implements beside Store; a store that does
// not is an error.
func InTxAs[S any](ctx context.Context, k Kernel, fn func(ctx context.Context, tx S) error) error {
	return k.s.store.InTx(ctx, func(ctx context.Context, tx Store) error {
		own, ok := tx.(S)
		if !ok {
			return fmt.Errorf("notify: the store %T does not implement %v", tx, reflect.TypeFor[S]())
		}
		return fn(ctx, own)
	})
}
