// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people

import (
	"context"
	"errors"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ImportPreferences brings a person's preferences over from another chat
// (internal/modules/imports): each one from names (empty for one the
// source has none of) is set only while the account still has the
// default, so a person who chose one in Aiyori keeps it, and an import
// that runs again undoes no change made since. Their devices hear
// preferences.changed. It checks no caller: the imports module allows
// only admins.
func (s *Service) ImportPreferences(ctx context.Context, userID uuid.UUID, from identity.Preferences) error {
	return identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		now, err := tx.PreferencesOf(ctx, userID)
		if errors.Is(err, identity.ErrNotFound) {
			now, err = identity.DefaultPreferences, nil
		}
		if err != nil {
			return err
		}
		change, changed := PreferencesChange{}, false
		fill := func(to **string, current, def, value string) {
			if value != "" && current == def && value != current {
				*to, changed = &value, true
			}
		}
		d := identity.DefaultPreferences
		fill(&change.Theme, now.Theme, d.Theme, from.Theme)
		fill(&change.Density, now.Density, d.Density, from.Density)
		fill(&change.Language, now.Language, d.Language, from.Language)
		fill(&change.TimeFormat, now.TimeFormat, d.TimeFormat, from.TimeFormat)
		fill(&change.SendKey, now.SendKey, d.SendKey, from.SendKey)
		if !changed {
			return nil
		}
		if err := change.Validate(); err != nil {
			return err
		}
		if _, err := tx.UpdatePreferences(ctx, userID, change, s.kernel.Now()); err != nil {
			return err
		}
		return tx.Emit(ctx, identity.PreferencesEvent(userID))
	})
}
