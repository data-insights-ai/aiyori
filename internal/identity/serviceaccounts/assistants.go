// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package serviceaccounts

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/accounts"
)

// NewAssistantAccount is what the assistant module creates an assistant's
// account with. Empty initials are taken from the display name.
type NewAssistantAccount struct {
	ID          uuid.UUID
	DisplayName string
	Initials    string
	// OwnerID is the person it belongs to; nil for the organization.
	OwnerID   *uuid.UUID
	CreatedBy uuid.UUID
}

// AssistantProfile is what owners and admins change of an assistant's
// account. Empty initials are taken from the display name.
type AssistantProfile struct {
	DisplayName string
	Initials    string
}

// The methods below serve the assistant module, which decides who may
// manage an assistant (docs/explanation/assistants.md); like Active they
// check no caller.

// CreateAssistantAccount creates the account of an assistant. It has the
// role member, no address, passkeys or sessions.
func (s *Service) CreateAssistantAccount(ctx context.Context, a NewAssistantAccount) (identity.User, error) {
	// A personal assistant outlives its owner (the erasure hands it to the
	// organization), so a demo visitor gets none.
	if a.OwnerID != nil {
		if err := s.kernel.RefuseInDemo("a personal assistant"); err != nil {
			return identity.User{}, err
		}
	}
	profile, err := normalizeProfile(AssistantProfile{DisplayName: a.DisplayName, Initials: a.Initials})
	if err != nil {
		return identity.User{}, err
	}
	// The handle is never used (no passkeys); the column wants a unique one.
	handle := make([]byte, 32)
	if _, err := io.ReadFull(s.kernel.Random(), handle); err != nil {
		return identity.User{}, fmt.Errorf("random user handle: %w", err)
	}
	u := identity.User{
		ID: a.ID, Kind: identity.KindAssistant, DisplayName: profile.DisplayName, Initials: profile.Initials, Role: identity.RoleMember,
		Handle: handle, CreatedAt: s.kernel.Now(), CreatedBy: new(a.CreatedBy), OwnerID: a.OwnerID,
	}
	if err := s.store.InsertUser(ctx, u); err != nil {
		return identity.User{}, fmt.Errorf("create assistant account: %w", err)
	}
	return u, nil
}

// AssistantAccount returns an assistant's account; identity.ErrNotFound for any
// other id.
func (s *Service) AssistantAccount(ctx context.Context, id uuid.UUID) (identity.User, error) {
	u, err := s.store.UserByID(ctx, id)
	if err != nil {
		return identity.User{}, err
	}
	if u.Kind != identity.KindAssistant {
		return identity.User{}, identity.ErrNotFound
	}
	return u, nil
}

// AssistantAccounts lists every assistant's account by display name.
func (s *Service) AssistantAccounts(ctx context.Context) ([]identity.User, error) {
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	return slices.DeleteFunc(users, func(u identity.User) bool { return u.Kind != identity.KindAssistant }), nil
}

// UpdateAssistantAccount changes an assistant's name and initials.
func (s *Service) UpdateAssistantAccount(ctx context.Context, id uuid.UUID, change AssistantProfile) (identity.User, error) {
	profile, err := normalizeProfile(change)
	if err != nil {
		return identity.User{}, err
	}
	// A new name or initials show everywhere at once (ProfileUpdated).
	if err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.SetAssistantProfile(ctx, id, profile.DisplayName, profile.Initials); err != nil {
			return err
		}
		return tx.Emit(ctx, identity.ProfileEvent(id))
	}); err != nil {
		return identity.User{}, err
	}
	return s.store.UserByID(ctx, id)
}

// SetAssistantDisabled disables an assistant like DisableUser does an
// account (its keys end at once), or enables it again.
func (s *Service) SetAssistantDisabled(ctx context.Context, id uuid.UUID, disabled bool) (identity.User, error) {
	if _, err := s.AssistantAccount(ctx, id); err != nil {
		return identity.User{}, err
	}
	if disabled {
		return accounts.Disable(ctx, s.kernel, id, nil)
	}
	return accounts.Enable(ctx, s.kernel, id)
}

// maxInitials is how many characters an avatar shows.
const maxInitials = 2

func normalizeProfile(p AssistantProfile) (AssistantProfile, error) {
	name, err := identity.NormalizeName("display name", p.DisplayName)
	if err != nil {
		return AssistantProfile{}, err
	}
	initials := strings.ToUpper(strings.TrimSpace(p.Initials))
	if initials == "" {
		initials = initialsOf(name)
	}
	if n := utf8.RuneCountInString(initials); n < 1 || n > maxInitials || strings.IndexFunc(initials, notLetterOrDigit) >= 0 {
		return AssistantProfile{}, fmt.Errorf("%w: initials: one or two letters or digits", identity.ErrInvalidInput)
	}
	return AssistantProfile{DisplayName: name, Initials: initials}, nil
}

// initialsOf takes the first letter or digit of the first two words, as
// the web app does for people; "?" when there is none, which the caller
// refuses.
func initialsOf(name string) string {
	var out []rune
	for word := range strings.FieldsSeq(name) {
		if i := strings.IndexFunc(word, func(r rune) bool { return !notLetterOrDigit(r) }); i >= 0 {
			r, _ := utf8.DecodeRuneInString(word[i:])
			out = append(out, unicode.ToUpper(r))
		}
		if len(out) == maxInitials {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

func notLetterOrDigit(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }
