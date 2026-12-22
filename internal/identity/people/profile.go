// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// ProfileChange is a change of the caller's profile; nil fields stay as
// they are and an empty text clears its field.
type ProfileChange struct {
	DisplayName    *string
	Title          *string
	Pronouns       *string
	TimeZone       *string
	TimeZoneHidden *bool
	Phone          *string
	EmailVisible   *bool
}

// The longest texts of a profile, in characters.
const (
	maxTitle    = 100
	maxPronouns = 40
	maxPhone    = 40
)

// Profile returns an enabled account with its profile, for everyone
// signed in; a disabled one is identity.ErrNotFound, as in the directory,
// and for a guest one it shares no channel with.
func (s *Service) Profile(ctx context.Context, userID uuid.UUID) (identity.Person, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Person{}, err
	}
	if seen, err := s.kernel.Seen(ctx, p); err != nil {
		return identity.Person{}, err
	} else if seen != nil && !slices.Contains(seen, userID) {
		return identity.Person{}, identity.ErrNotFound
	}
	u, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return identity.Person{}, err
	}
	if u.Disabled {
		return identity.Person{}, identity.ErrNotFound
	}
	one := []identity.User{u}
	if err := withManagers(ctx, s.store, one); err != nil {
		return identity.Person{}, err
	}
	u = one[0]
	profile, err := s.profileOf(ctx, s.store, userID)
	if err != nil {
		return identity.Person{}, err
	}
	person := shown(u, profile, p.UserID == userID)
	person.Addable = identity.AddableBy(p, u)
	person.Directable = identity.DirectableBy(p, u)
	return person, nil
}

// shown is what others may see of an account: no passkey handle, and the
// address and the time zone only when the account shows them or the caller
// is the account.
func shown(u identity.User, p identity.Profile, self bool) identity.Person {
	u.Handle = nil
	if !self && !p.EmailVisible {
		u.Email = ""
	}
	if !self && p.TimeZoneHidden {
		p.TimeZone = ""
	}
	return identity.Person{User: u, Profile: p}
}

// profileOf is the stored profile, or an empty one for an account that
// never changed it.
func (s *Service) profileOf(ctx context.Context, store Store, userID uuid.UUID) (identity.Profile, error) {
	p, err := store.ProfileOf(ctx, userID)
	if errors.Is(err, identity.ErrNotFound) {
		return identity.Profile{UserID: userID}, nil
	}
	return p, err
}

// UpdateProfile changes the caller's own profile and tells everyone signed
// in (ProfileUpdated), so names and avatars refresh.
func (s *Service) UpdateProfile(ctx context.Context, change ProfileChange) (identity.Person, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Person{}, err
	}
	u, err := s.store.UserByID(ctx, p.UserID)
	if err != nil {
		return identity.Person{}, err
	}
	// A name or title sent back as stored is no change, so one stored
	// before a stricter check never stops saving the other fields.
	if change, _, err = s.differing(ctx, u, change); err != nil {
		return identity.Person{}, err
	}
	if change, err = normalizeChange(change); err != nil {
		return identity.Person{}, err
	}
	if err := s.apply(ctx, p.UserID, change); err != nil {
		return identity.Person{}, err
	}
	return s.Profile(ctx, p.UserID)
}

// apply writes a normalized change of userID's profile and tells everyone
// signed in; what an identity provider manages is refused (refuseManaged).
func (s *Service) apply(ctx context.Context, userID uuid.UUID, change ProfileChange) error {
	if err := s.refuseManaged(ctx, userID, change); err != nil {
		return err
	}
	// Only the fields sent are written, so two changes at once both hold.
	return identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		if err := tx.ChangeProfile(ctx, userID, change, s.kernel.Now()); err != nil {
			return err
		}
		if err := s.rename(ctx, tx, userID, change.DisplayName); err != nil {
			return err
		}
		return tx.Emit(ctx, identity.ProfileEvent(userID))
	})
}

// refuseManaged refuses a change of the name, or of a title, that an
// identity provider manages (provisioning): it changes there, and comes
// back with the next sync otherwise.
func (s *Service) refuseManaged(ctx context.Context, userID uuid.UUID, c ProfileChange) error {
	if c.DisplayName == nil && c.Title == nil {
		return nil
	}
	managed, err := s.store.Managers(ctx, []uuid.UUID{userID})
	if err != nil {
		return fmt.Errorf("read the managed accounts: %w", err)
	}
	by, ok := managed[userID]
	switch {
	case ok && c.DisplayName != nil:
		return fmt.Errorf("%w: displayName: %s manages the name; change it there", identity.ErrConflict, by.Provider)
	case ok && by.Title && c.Title != nil:
		return fmt.Errorf("%w: title: %s manages the title; change it there", identity.ErrConflict, by.Provider)
	}
	return nil
}

// AdminChange is an admin's change of a person's name or title; nil
// fields stay as they are and an empty title clears it.
type AdminChange struct {
	DisplayName *string
	Title       *string
}

// UpdatePerson is an admin changing a person's name or title, as
// Mattermost's and Slack's admins edit them, by the rules of the person's
// own change (UpdateProfile): what an identity provider manages changes
// there only (ErrConflict). A disabled account is ErrNotFound, as in
// Profile. Only the fields that differ from the stored ones are written;
// everyone hears ProfileUpdated, and the audit entry names those fields,
// never their values (ADR 0011). A change of nothing writes nothing.
func (s *Service) UpdatePerson(ctx context.Context, userID uuid.UUID, c AdminChange) (identity.Person, error) {
	p, err := s.kernel.RequireAdmin(ctx)
	if err != nil {
		return identity.Person{}, err
	}
	if c.DisplayName == nil && c.Title == nil {
		return identity.Person{}, fmt.Errorf("%w: a name or a title to change", identity.ErrInvalidInput)
	}
	u, err := s.store.UserByID(ctx, userID)
	if err != nil {
		return identity.Person{}, err
	}
	if u.Disabled {
		return identity.Person{}, identity.ErrNotFound
	}
	if u.Kind != identity.KindPerson {
		return identity.Person{}, fmt.Errorf("%w: userId: only a person's name and title change here", identity.ErrInvalidInput)
	}
	change, fields, err := s.differing(ctx, u, ProfileChange{DisplayName: c.DisplayName, Title: c.Title})
	if err != nil {
		return identity.Person{}, err
	}
	if change, err = normalizeChange(change); err != nil {
		return identity.Person{}, err
	}
	if len(fields) == 0 {
		return s.Profile(ctx, userID)
	}
	if err := s.apply(ctx, userID, change); err != nil {
		return identity.Person{}, err
	}
	s.kernel.Record(ctx, p, audit.UserProfileChanged, identity.UserTarget(userID), map[string]string{"fields": strings.Join(fields, ",")})
	return s.Profile(ctx, userID)
}

// differing keeps of a change of u's name and title what differs from
// the stored values, trimmed as they are stored, and names those fields;
// it checks nothing, so a value stored before a stricter check may come
// back unchanged.
func (s *Service) differing(ctx context.Context, u identity.User, c ProfileChange) (ProfileChange, []string, error) {
	var fields []string
	if c.DisplayName != nil {
		if strings.TrimSpace(*c.DisplayName) == u.DisplayName {
			c.DisplayName = nil
		} else {
			fields = append(fields, "displayName")
		}
	}
	if c.Title != nil {
		stored, err := s.profileOf(ctx, s.store, u.ID)
		if err != nil {
			return c, nil, err
		}
		if strings.TrimSpace(*c.Title) == stored.Title {
			c.Title = nil
		} else {
			fields = append(fields, "title")
		}
	}
	return c, fields, nil
}

func (s *Service) rename(ctx context.Context, tx Store, userID uuid.UUID, raw *string) error {
	if raw == nil {
		return nil
	}
	name, err := identity.NormalizeName("displayName", *raw)
	if err != nil {
		return err
	}
	return tx.SetDisplayName(ctx, userID, name)
}

// normalizeChange checks the fields sent and returns them normalized.
func normalizeChange(c ProfileChange) (ProfileChange, error) {
	var errs []error
	set := func(field **string, check func(string) (string, error)) {
		if *field == nil {
			return
		}
		v, err := check(**field)
		errs = append(errs, err)
		*field = &v
	}
	set(&c.Title, textOf("title", maxTitle))
	set(&c.Pronouns, textOf("pronouns", maxPronouns))
	set(&c.Phone, normalizePhone)
	set(&c.TimeZone, normalizeTimeZone)
	return c, errors.Join(errs...)
}

// textOf checks a one-line text of at most limit characters.
func textOf(field string, limit int) func(string) (string, error) {
	return func(raw string) (string, error) {
		v := strings.TrimSpace(raw)
		if !utf8.ValidString(v) || utf8.RuneCountInString(v) > limit || identity.Unprintable(v) {
			return "", fmt.Errorf("%w: %s: one line of at most %d characters", identity.ErrInvalidInput, field, limit)
		}
		return v, nil
	}
}

// normalizePhone keeps a number as written, with digits, spaces and the
// usual separators only.
func normalizePhone(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if utf8.RuneCountInString(v) > maxPhone || strings.IndexFunc(v, func(r rune) bool {
		return !unicode.IsDigit(r) && !strings.ContainsRune("+-()./ ", r)
	}) >= 0 {
		return "", fmt.Errorf("%w: phone: digits, spaces and + - ( ) . / only, at most %d characters", identity.ErrInvalidInput, maxPhone)
	}
	return v, nil
}

// normalizeTimeZone accepts an IANA time zone name, or empty.
func normalizeTimeZone(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if _, err := time.LoadLocation(v); err != nil || v == "Local" {
		return "", fmt.Errorf("%w: timeZone: not an IANA time zone such as Europe/Vienna", identity.ErrInvalidInput)
	}
	return v, nil
}
