// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package identitytest

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/people"
)

// ProfileOf implements identity.Store.
func (s *Store) ProfileOf(_ context.Context, userID uuid.UUID) (identity.Profile, error) {
	defer s.lock()()
	p, ok := s.data.profiles[userID]
	return found(p, ok)
}

// ProfilesOf implements identity.Store.
func (s *Store) ProfilesOf(_ context.Context, ids []uuid.UUID) ([]identity.Profile, error) {
	defer s.lock()()
	var out []identity.Profile
	for _, id := range ids {
		if p, ok := s.data.profiles[id]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// ChangeProfile implements identity.Store.
func (s *Store) ChangeProfile(_ context.Context, userID uuid.UUID, c people.ProfileChange, at time.Time) error {
	defer s.lock()()
	p := s.data.profiles[userID]
	p.UserID, p.UpdatedAt = userID, at
	for dst, src := range map[*string]*string{&p.Title: c.Title, &p.Pronouns: c.Pronouns, &p.TimeZone: c.TimeZone, &p.Phone: c.Phone} {
		if src != nil {
			*dst = *src
		}
	}
	if c.TimeZoneHidden != nil {
		p.TimeZoneHidden = *c.TimeZoneHidden
	}
	if c.EmailVisible != nil {
		p.EmailVisible = *c.EmailVisible
	}
	s.data.profiles[userID] = p
	return nil
}

// SetAvatar implements pictures.Store.
func (s *Store) SetAvatar(_ context.Context, userID, version uuid.UUID, at time.Time) error {
	defer s.lock()()
	p := s.data.profiles[userID]
	p.UserID, p.Avatar, p.AvatarSource, p.UpdatedAt = userID, version, identity.AvatarUploaded, at
	s.data.profiles[userID] = p
	return nil
}

// SetSignOnAvatar implements pictures.Store.
func (s *Store) SetSignOnAvatar(_ context.Context, userID, version uuid.UUID, picture []byte, at time.Time) (bool, error) {
	defer s.lock()()
	p := s.data.profiles[userID]
	p.UserID, p.AvatarPicture, p.UpdatedAt = userID, picture, at
	s.data.pictureVersions[userID] = version
	shown := !p.HasAvatar() || p.AvatarSource == identity.AvatarSignOn
	if shown {
		p.Avatar, p.AvatarSource = version, identity.AvatarSignOn
	}
	s.data.profiles[userID] = p
	return shown, nil
}

// RemoveAvatar implements pictures.Store.
func (s *Store) RemoveAvatar(_ context.Context, userID uuid.UUID, at time.Time) (identity.AvatarSource, error) {
	defer s.lock()()
	p := s.data.profiles[userID]
	if !p.HasAvatar() {
		return "", identity.ErrNotFound
	}
	removed := p.AvatarSource
	p.Avatar, p.AvatarSource, p.UpdatedAt = uuid.UUID{}, "", at
	switch {
	case removed != identity.AvatarUploaded:
		p.AvatarPicture = nil
		delete(s.data.pictureVersions, userID)
	case p.AvatarPicture != nil:
		p.Avatar, p.AvatarSource = s.data.pictureVersions[userID], identity.AvatarSignOn
	}
	s.data.profiles[userID] = p
	return removed, nil
}

// SetDisplayName implements identity.Store.
func (s *Store) SetDisplayName(_ context.Context, userID uuid.UUID, name string) error {
	defer s.lock()()
	u, ok := s.data.users[userID]
	if !ok {
		return identity.ErrNotFound
	}
	u.DisplayName = name
	s.data.users[userID] = u
	return nil
}

// Emit implements identity.Store; Events returns what committed.
func (s *Store) Emit(_ context.Context, e identity.Event) error {
	defer s.lock()()
	s.data.events = append(s.data.events, e)
	return nil
}

// Events returns the events of committed transactions, oldest first.
func (s *Store) Events() []identity.Event {
	defer s.lock()()
	return slices.Clone(s.data.events)
}
