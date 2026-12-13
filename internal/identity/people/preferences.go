// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// PreferencesChange names the preferences to change; nil keeps one.
type PreferencesChange struct {
	Theme, Density, Language, TimeFormat, SendKey *string
	LinkPreviews, UnreadSection, JoinLeave        *bool
	// PreviewMyLinks lets the links the person posts get previews.
	PreviewMyLinks *bool
}

// preferenceChoices are the values each preference may take.
var preferenceChoices = []struct {
	name    string
	field   func(*PreferencesChange) *string
	allowed []string
}{
	{"theme", func(c *PreferencesChange) *string { return c.Theme }, []string{"auto", "light", "dark"}},
	{"density", func(c *PreferencesChange) *string { return c.Density }, []string{"comfortable", "compact", "spacious"}},
	{"language", func(c *PreferencesChange) *string { return c.Language }, []string{"auto", "en", "de", "es"}},
	{"timeFormat", func(c *PreferencesChange) *string { return c.TimeFormat }, []string{"auto", "h12", "h24"}},
	{"sendKey", func(c *PreferencesChange) *string { return c.SendKey }, []string{"enter", "modEnter"}},
}

// Validate returns identity.ErrInvalidInput naming the first value that is not one
// of its preference's choices.
func (c PreferencesChange) Validate() error {
	for _, choice := range preferenceChoices {
		if v := choice.field(&c); v != nil && !slices.Contains(choice.allowed, *v) {
			return fmt.Errorf("%w: %s: must be one of %v", identity.ErrInvalidInput, choice.name, choice.allowed)
		}
	}
	return nil
}

// Apply returns p with the change's values in place of its own.
func (c PreferencesChange) Apply(p identity.Preferences) identity.Preferences {
	set := func(to *string, from *string) {
		if from != nil {
			*to = *from
		}
	}
	set(&p.Theme, c.Theme)
	set(&p.Density, c.Density)
	set(&p.Language, c.Language)
	set(&p.TimeFormat, c.TimeFormat)
	set(&p.SendKey, c.SendKey)
	for to, from := range map[*bool]*bool{
		&p.LinkPreviews: c.LinkPreviews, &p.UnreadSection: c.UnreadSection, &p.JoinLeave: c.JoinLeave, &p.PreviewMyLinks: c.PreviewMyLinks,
	} {
		if from != nil {
			*to = *from
		}
	}
	return p
}

// MyPreferences returns the caller's preferences, the defaults until they
// change one.
func (s *Service) MyPreferences(ctx context.Context) (identity.Preferences, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Preferences{}, err
	}
	prefs, err := s.store.PreferencesOf(ctx, p.UserID)
	if errors.Is(err, identity.ErrNotFound) {
		return identity.DefaultPreferences, nil
	}
	return prefs, err
}

// LinkPreviewsOf reports whether the links a person posts get previews
// (identity.Preferences.PreviewMyLinks): the default until they turn
// it off. It checks no caller: the previews module asks it for a message's
// author.
func (s *Service) LinkPreviewsOf(ctx context.Context, userID uuid.UUID) (bool, error) {
	prefs, err := s.store.PreferencesOf(ctx, userID)
	if errors.Is(err, identity.ErrNotFound) {
		return identity.DefaultPreferences.PreviewMyLinks, nil
	}
	return prefs.PreviewMyLinks, err
}

// UpdateMyPreferences changes the caller's preferences named in change and
// returns all of them. Two changes at once to different preferences both
// hold: the store applies each field on its own. The caller's other
// devices hear preferences.changed on their own topic, in the same
// transaction.
func (s *Service) UpdateMyPreferences(ctx context.Context, change PreferencesChange) (identity.Preferences, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Preferences{}, err
	}
	if err := change.Validate(); err != nil {
		return identity.Preferences{}, err
	}
	var prefs identity.Preferences
	err = identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		var err error
		if prefs, err = tx.UpdatePreferences(ctx, p.UserID, change, s.kernel.Now()); err != nil {
			return err
		}
		return tx.Emit(ctx, identity.PreferencesEvent(p.UserID))
	})
	return prefs, err
}

// Recipient is an enabled person's account and the language their mail
// and pushes are written in: their own choice, else the workspace's
// default. It wraps identity.ErrNotFound for anyone else (disabled, a service
// account, an assistant). It checks no caller: notify asks it before a
// push or a mail to that person.
func (s *Service) Recipient(ctx context.Context, userID uuid.UUID) (identity.User, string, error) {
	u, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return identity.User{}, "", err
	}
	if u.Disabled || u.Kind != identity.KindPerson {
		return identity.User{}, "", fmt.Errorf("%w: no enabled person", identity.ErrNotFound)
	}
	language, err := s.LanguageOf(ctx, userID)
	return u, language, err
}

// LanguageOf is the language a mail to the account is written in, as
// Recipient's, for any account: the notice to an address a provider
// replaced goes also when the same change disabled the account. It checks
// no caller.
func (s *Service) LanguageOf(ctx context.Context, userID uuid.UUID) (string, error) {
	language := identity.DefaultPreferences.Language
	if prefs, err := s.store.PreferencesOf(ctx, userID); err == nil {
		language = prefs.Language
	} else if !errors.Is(err, identity.ErrNotFound) {
		return "", err
	}
	if language == "auto" {
		w, err := s.core.Workspace(ctx)
		if err != nil {
			return "", err
		}
		language = w.DefaultLanguage
	}
	if !slices.Contains(identity.Languages, language) {
		language = "en"
	}
	return language, nil
}
