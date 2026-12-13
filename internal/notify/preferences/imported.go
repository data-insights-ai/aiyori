// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package preferences

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/notify"
)

// ImportSettings brings a person's notification defaults over from
// another chat (internal/modules/imports): the level and the keywords,
// each only while the person still has the default (mentions, no
// keywords), so a choice made in Aiyori stays and an import that runs
// again undoes nothing. An empty level or no keywords set nothing;
// keywords beyond what a person may have are left out. It checks no
// caller: the imports module allows only admins.
func (s *Service) ImportSettings(ctx context.Context, userID uuid.UUID, level notify.Level, keywords []string) error {
	if level != "" && !level.Valid() {
		return fmt.Errorf("%w: level: all, mentions or nothing", notify.ErrInvalidInput)
	}
	keywords = importedKeywords(keywords)
	return notify.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		st, err := tx.LockSettings(ctx, userID, s.kernel.Now())
		if err != nil {
			return err
		}
		defaults, changed := notify.DefaultSettings(userID), false
		if level != "" && st.Level == defaults.Level && level != st.Level {
			st.Level, changed = level, true
		}
		if len(keywords) > 0 && len(st.Keywords) == 0 {
			st.Keywords, changed = keywords, true
		}
		if !changed {
			return nil
		}
		if err := tx.SaveSettings(ctx, st, s.kernel.Now()); err != nil {
			return err
		}
		return tx.Emit(ctx, notify.UserEvent(notify.SettingsChanged, userID))
	})
}

// importedKeywords are the keywords of raw a person may have, in order,
// at most MaxKeywords.
func importedKeywords(raw []string) []string {
	var out []string
	for _, k := range raw {
		if norm, err := normalizeKeywords([]string{k}); err == nil && len(norm) == 1 && !slices.Contains(out, norm[0]) && len(out) < MaxKeywords {
			out = append(out, norm[0])
		}
	}
	return out
}

// ImportChannel brings a person's override for one conversation over
// from another chat: a level of its own and mute, only where the person
// has none for it yet. It checks no caller.
func (s *Service) ImportChannel(ctx context.Context, userID uuid.UUID, c notify.ChannelSettings) error {
	if c.Level != "" && !c.Level.Valid() {
		return fmt.Errorf("%w: level: all, mentions or nothing", notify.ErrInvalidInput)
	}
	if c.Level == "" && !c.Muted {
		return nil
	}
	return notify.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if _, err := tx.LockSettings(ctx, userID, s.kernel.Now()); err != nil {
			return err
		}
		have, err := tx.ChannelSettingsOfUser(ctx, userID)
		if err != nil || slices.ContainsFunc(have, func(h notify.ChannelSettings) bool { return h.ChannelID == c.ChannelID }) {
			return err
		}
		if err := tx.SaveChannelSettings(ctx, userID, c); err != nil {
			return err
		}
		return tx.Emit(ctx, notify.UserEvent(notify.SettingsChanged, userID))
	})
}
