// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/serviceaccounts"
)

// Create creates an assistant: its settings here, then its account in
// identity, so every listed account has settings. Admins create the
// organization's; a person creates their own.
func (s *Service) Create(ctx context.Context, in NewAssistant) (Assistant, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Assistant{}, err
	}
	owner, err := s.owner(ctx, p, in.Owner)
	if err != nil {
		return Assistant{}, err
	}
	settings := Settings{
		AssistantID: uuid.NewV7(), Provider: in.Provider, Model: in.Model, Instructions: in.Instructions, Browser: in.Browser,
		Workspace: in.Workspace, Web: in.Web, Connectors: in.Connectors, UpdatedAt: s.now(), Version: 1,
	}
	if settings, err = s.checked(settings); err != nil {
		return Assistant{}, err
	}
	if err := s.store.InsertSettings(ctx, settings); err != nil {
		return Assistant{}, fmt.Errorf("save settings: %w", err)
	}
	account, err := s.accounts.CreateAssistantAccount(ctx, serviceaccounts.NewAssistantAccount{
		ID: settings.AssistantID, DisplayName: in.DisplayName, Initials: in.Initials, OwnerID: owner, CreatedBy: p.UserID,
	})
	if err != nil {
		// The rollback runs even when the request was canceled, which may
		// be why the account failed.
		return Assistant{}, errors.Join(err, s.store.DeleteSettings(context.WithoutCancel(ctx), settings.AssistantID))
	}
	created := view(account, settings)
	s.record(ctx, audit.AssistantCreated, created.ID, createdDetails(created))
	s.menusChanged(ctx)
	return created, nil
}

// owner is the OwnerID of a new assistant, if the caller may create it.
func (s *Service) owner(ctx context.Context, p identity.Principal, o Owner) (*uuid.UUID, error) {
	switch o {
	case OwnerOrganization:
		if !p.ActsAsAdmin() {
			return nil, ErrForbidden
		}
		return nil, nil
	case OwnerMe:
		kinds, err := s.accounts.Kinds(ctx, []uuid.UUID{p.UserID})
		if err != nil {
			return nil, fmt.Errorf("look up the caller: %w", err)
		}
		// Only people own assistants: not a service account, nor an
		// assistant creating more of itself.
		if kinds[p.UserID] != identity.KindPerson {
			return nil, ErrForbidden
		}
		return new(p.UserID), nil
	default:
		return nil, fmt.Errorf("%w: owner: organization or me", ErrInvalidInput)
	}
}

// checked validates provider and model against the catalog, and the
// instructions.
func (s *Service) checked(in Settings) (Settings, error) {
	if _, ok := s.models.Catalog().Model(in.Provider, in.Model); !ok {
		return Settings{}, fmt.Errorf("%w: model: not one of listAssistantModels for its provider", ErrInvalidInput)
	}
	text, err := normalizeInstructions(in.Instructions)
	if err != nil {
		return Settings{}, err
	}
	in.Instructions = text
	if in.Connectors, err = in.Connectors.normalized(); err != nil {
		return Settings{}, err
	}
	return in, nil
}

// Assistants lists what the caller sees, by display name.
func (s *Service) Assistants(ctx context.Context) ([]Assistant, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	accounts, err := s.accounts.AssistantAccounts(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := s.store.AllSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Assistant, 0, len(accounts))
	for _, account := range accounts {
		if set, ok := settings[account.ID]; ok {
			if a := view(account, set); sees(p, a) {
				out = append(out, a)
			}
		}
	}
	return out, nil
}

// Assistant returns one assistant the caller sees.
func (s *Service) Assistant(ctx context.Context, id uuid.UUID) (Assistant, error) {
	_, a, err := s.visible(ctx, id)
	return a, err
}

// Update changes an assistant the caller manages.
//
// Name and initials are identity's, model and instructions this module's,
// in two stores without a shared transaction. The account is changed
// first, because identity checks name and initials; the settings, a new
// version, are written only when what changes behavior changes
// (changesBehavior), and only if their version is still the one read
// here. So a change on a stale read (c.Version) is refused before
// anything is written, and
// of two changes racing between read and write the second is refused
// with ErrConflict, but by then its name and initials are stored: that
// partial update is the remaining risk, it needs two people saving the
// same assistant within milliseconds, and saving again repairs it.
func (s *Service) Update(ctx context.Context, id uuid.UUID, c Change) (Assistant, error) {
	a, err := s.managed(ctx, id)
	if err != nil {
		return Assistant{}, err
	}
	if c.Version != 0 && c.Version != a.Version {
		return Assistant{}, fmt.Errorf("%w: version: %d is no longer current", ErrConflict, c.Version)
	}
	settings := a.Settings
	set(&settings.Provider, c.Provider)
	set(&settings.Model, c.Model)
	set(&settings.Instructions, c.Instructions)
	set(&settings.Browser, c.Browser)
	set(&settings.Workspace, c.Workspace)
	set(&settings.Web, c.Web)
	set(&settings.Connectors, c.Connectors)
	settings.UpdatedAt = s.now()
	if settings, err = s.checked(settings); err != nil {
		return Assistant{}, err
	}
	// The account first: identity checks the name and initials, so a
	// refused change leaves the settings as they were.
	if c.DisplayName != nil || c.Initials != nil {
		profile := serviceaccounts.AssistantProfile{DisplayName: a.DisplayName, Initials: a.Initials}
		set(&profile.DisplayName, c.DisplayName)
		set(&profile.Initials, c.Initials)
		account, err := s.accounts.UpdateAssistantAccount(ctx, id, profile)
		if err != nil {
			return Assistant{}, err
		}
		a.DisplayName, a.Initials = account.DisplayName, account.Initials
	}
	if changesBehavior(a.Settings, settings) {
		if err := s.store.UpdateSettings(ctx, settings); err != nil {
			return Assistant{}, fmt.Errorf("save settings: %w", err)
		}
		settings.Version++
		a.Settings = settings
	}
	if c.Connectors != nil {
		if err := s.store.SetConnectorLimit(ctx, id, settings.Connectors); err != nil {
			return Assistant{}, fmt.Errorf("save the connectors: %w", err)
		}
		a.Connectors = settings.Connectors
	}
	if c.Default != nil {
		if err := s.store.SetDefault(ctx, id, a.OwnerID, *c.Default); err != nil {
			return Assistant{}, fmt.Errorf("save the default: %w", err)
		}
		a.Default = *c.Default
		s.menusChanged(ctx)
	}
	s.record(ctx, audit.AssistantUpdated, id, changeDetails(c, settings))
	return a, nil
}

// SetDisabled disables an assistant the caller manages (its keys end), or
// enables it again; enabling restores access, so it needs a browser
// session as enabling any account does (ADR 0009).
func (s *Service) SetDisabled(ctx context.Context, id uuid.UUID, disabled bool) (Assistant, error) {
	a, err := s.managed(ctx, id)
	if err != nil {
		return Assistant{}, err
	}
	if p, _ := identity.PrincipalFrom(ctx); !disabled && p.ViaKey() {
		return Assistant{}, ErrForbidden
	}
	account, err := s.accounts.SetAssistantDisabled(ctx, id, disabled)
	if err != nil {
		return Assistant{}, err
	}
	action := audit.AssistantEnabled
	if disabled {
		action = audit.AssistantDisabled
	}
	s.record(ctx, action, id, nil)
	s.menusChanged(ctx)
	return view(account, a.Settings), nil
}

// visible loads an assistant; one the caller may not see is ErrNotFound.
func (s *Service) visible(ctx context.Context, id uuid.UUID) (identity.Principal, Assistant, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, Assistant{}, err
	}
	account, err := s.accounts.AssistantAccount(ctx, id)
	if errors.Is(err, identity.ErrNotFound) {
		return identity.Principal{}, Assistant{}, ErrNotFound
	}
	if err != nil {
		return identity.Principal{}, Assistant{}, err
	}
	settings, err := s.store.Settings(ctx, id)
	if err != nil {
		return identity.Principal{}, Assistant{}, err
	}
	a := view(account, settings)
	if !sees(p, a) {
		return identity.Principal{}, Assistant{}, ErrNotFound
	}
	return p, a, nil
}

// managed loads an assistant the caller may change.
func (s *Service) managed(ctx context.Context, id uuid.UUID) (Assistant, error) {
	p, a, err := s.visible(ctx, id)
	if err != nil {
		return Assistant{}, err
	}
	if !manages(p, a) {
		return Assistant{}, ErrForbidden
	}
	return a, nil
}

func view(account identity.User, settings Settings) Assistant {
	return Assistant{
		ID: account.ID, DisplayName: account.DisplayName, Initials: account.Initials, OwnerID: account.OwnerID,
		Disabled: account.Disabled, CreatedAt: account.CreatedAt, Settings: settings,
	}
}

// set replaces *field with the value a change names; empty initials are
// then taken from the name again.
func set[T any](field, value *T) {
	if value != nil {
		*field = *value
	}
}

// changesBehavior says whether after answers differently from before:
// another provider, model, instructions, browser, workspace or web saves a new version
// (feedback compares versions); a name, initials or the default do not.
func changesBehavior(before, after Settings) bool {
	return before.Provider != after.Provider || before.Model != after.Model || before.Instructions != after.Instructions ||
		before.Browser != after.Browser || before.Workspace != after.Workspace || before.Web != after.Web
}

// AccessEnded runs after identity disabled an account (with its owner,
// say): a disabled assistant answers no more commands, so the menus
// refetch. Other accounts change no menu.
func (s *Service) AccessEnded(ctx context.Context, id uuid.UUID) {
	if _, err := s.accounts.AssistantAccount(ctx, id); err == nil {
		s.menusChanged(ctx)
	}
}

// OwnerOf is an assistant's owner, nil for the organization's. It checks
// no caller: the skills module tells the owner of a change outside any
// request (a removed connector's skills).
func (s *Service) OwnerOf(ctx context.Context, id uuid.UUID) (*uuid.UUID, error) {
	account, err := s.accounts.AssistantAccount(ctx, id)
	if errors.Is(err, identity.ErrNotFound) {
		return nil, ErrNotFound
	}
	return account.OwnerID, err
}

// Managed loads an assistant the caller may change: ErrNotFound for one
// they may not see, ErrForbidden for one they only see. The skills of an
// assistant follow it (internal/modules/assistant/internal/skills).
func (s *Service) Managed(ctx context.Context, id uuid.UUID) (Assistant, error) {
	return s.managed(ctx, id)
}
