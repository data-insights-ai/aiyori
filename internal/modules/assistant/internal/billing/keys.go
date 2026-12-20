// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// maxSecret bounds a provider key; real ones are far shorter.
const maxSecret = 1000

// NewKey is a key to store: whose, for which provider, the secret and
// the limits.
type NewKey struct {
	Scope runs.KeyScope
	// ChannelID names the channel of a channel's key.
	ChannelID    uuid.UUID
	Provider     string
	Secret       runs.Secret
	MonthlyLimit *Micros
	PersonLimit  *Micros
}

// KeyView is a key with what it paid this month.
type KeyView struct {
	Key
	SpentThisMonth Micros
}

// KeyFilter picks the keys to list: of a scope, and for channels of one
// channel, or of every channel for an admin.
type KeyFilter struct {
	Scope     runs.KeyScope
	ChannelID *uuid.UUID
}

// Keys lists the keys the caller manages: the organization's for an
// admin, a channel's for its owners and admins (every channel's for an
// admin without ChannelID), the caller's own.
func (s *Service) Keys(ctx context.Context, f KeyFilter) ([]KeyView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	var owners []uuid.UUID
	switch {
	case f.Scope == runs.ScopeChannel && f.ChannelID != nil:
		if err := s.managesChannel(ctx, p, *f.ChannelID); err != nil {
			return nil, err
		}
		owners = []uuid.UUID{*f.ChannelID}
	case f.Scope == runs.ScopeChannel, f.Scope == runs.ScopeOrganization:
		if !p.ActsAsAdmin() {
			return nil, assistant.ErrForbidden
		}
	case f.Scope == runs.ScopePerson:
		owners = []uuid.UUID{p.UserID}
	default:
		return nil, invalid("scope", "organization, channel or person")
	}
	keys, err := s.store.Keys(ctx, f.Scope, owners)
	if err != nil {
		return nil, err
	}
	out := make([]KeyView, len(keys))
	from, to := monthOf(s.now())
	for i, k := range keys {
		spent, err := s.spent(ctx, k.ID, nil, from, to)
		if err != nil {
			return nil, err
		}
		out[i] = KeyView{Key: k, SpentThisMonth: spent}
	}
	return out, nil
}

// CreateKey stores a key the caller may manage; its owner holds at most
// one per provider (assistant.ErrConflict).
func (s *Service) CreateKey(ctx context.Context, in NewKey) (KeyView, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return KeyView{}, err
	}
	if s.demo && in.Scope == runs.ScopeChannel {
		return KeyView{}, fmt.Errorf("%w: a channel's key is off on a demo instance", assistant.ErrForbidden)
	}
	k := Key{ID: uuid.NewV7(), Scope: in.Scope, Provider: in.Provider, CreatedBy: p.UserID, CreatedAt: s.now(), UpdatedAt: s.now()}
	if k.OwnerID, err = s.newOwner(ctx, p, in); err != nil {
		return KeyView{}, err
	}
	if !s.models.Catalog().Providers()[in.Provider] {
		return KeyView{}, invalid("provider", "one of listAssistantModels")
	}
	if k.MonthlyLimit, k.PersonLimit, err = limitsFor(k.Scope, in.MonthlyLimit, in.PersonLimit); err != nil {
		return KeyView{}, err
	}
	sealed, last4, err := s.seal(ctx, k, in.Secret)
	if err != nil {
		return KeyView{}, err
	}
	k.Last4 = last4
	ev, err := s.event(ctx, k)
	if err != nil {
		return KeyView{}, err
	}
	if err := s.store.InsertKey(ctx, k, sealed, ev); err != nil {
		return KeyView{}, err
	}
	s.record(ctx, audit.AIKeyCreated, k)
	s.lift(ctx, k.Scope, k.OwnerID, uuid.UUID{})
	return KeyView{Key: k}, nil
}

// newOwner is the owner of a new key, if the caller may manage its keys.
func (s *Service) newOwner(ctx context.Context, p identity.Principal, in NewKey) (uuid.UUID, error) {
	switch in.Scope {
	case runs.ScopeOrganization:
		if !p.ActsAsAdmin() {
			return uuid.Nil(), assistant.ErrForbidden
		}
		return uuid.Nil(), nil
	case runs.ScopeChannel:
		return in.ChannelID, s.managesChannel(ctx, p, in.ChannelID)
	case runs.ScopePerson:
		return p.UserID, nil
	default:
		return uuid.Nil(), invalid("scope", "organization, channel or person")
	}
}

// managesChannel lets a channel's owners and admins manage its keys; a
// direct or end-to-end encrypted conversation has none, since no
// mention there is paid by a channel's key.
func (s *Service) managesChannel(ctx context.Context, p identity.Principal, id uuid.UUID) error {
	c, err := s.channels.Channel(ctx, id)
	if errors.Is(err, chat.ErrNotFound) {
		return assistant.ErrNotFound
	}
	if err != nil {
		return err
	}
	if c.Kind == chat.KindDirect || c.Encrypted {
		return invalid("channelId", "a channel that is not direct or end-to-end encrypted")
	}
	if c.Role != chat.RoleOwner && !p.ActsAsAdmin() {
		return assistant.ErrForbidden
	}
	return nil
}

// managedKey loads a key the caller may manage; any other is
// assistant.ErrNotFound, so ids reveal nothing.
func (s *Service) managedKey(ctx context.Context, id uuid.UUID) (Key, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Key{}, err
	}
	k, err := s.store.Key(ctx, id)
	if err != nil {
		return Key{}, err
	}
	switch k.Scope {
	case runs.ScopeOrganization:
		err = forbiddenUnless(p.ActsAsAdmin())
	case runs.ScopeChannel:
		err = s.managesChannel(ctx, p, k.OwnerID)
	default:
		err = forbiddenUnless(k.OwnerID == p.UserID)
	}
	if errors.Is(err, assistant.ErrForbidden) || errors.Is(err, assistant.ErrInvalidInput) {
		return Key{}, assistant.ErrNotFound
	}
	return k, err
}

func forbiddenUnless(ok bool) error {
	if ok {
		return nil
	}
	return assistant.ErrForbidden
}

// ReplaceSecret puts a new secret in place of a key's, for a rotated key.
func (s *Service) ReplaceSecret(ctx context.Context, id uuid.UUID, secret runs.Secret) (KeyView, error) {
	k, err := s.managedKey(ctx, id)
	if err != nil {
		return KeyView{}, err
	}
	sealed, last4, err := s.seal(ctx, k, secret)
	if err != nil {
		return KeyView{}, err
	}
	k.Last4, k.UpdatedAt = last4, s.now()
	ev, err := s.event(ctx, k)
	if err != nil {
		return KeyView{}, err
	}
	if err := s.store.ReplaceSecret(ctx, id, sealed, last4, k.UpdatedAt, ev); err != nil {
		return KeyView{}, err
	}
	s.record(ctx, audit.AIKeyReplaced, k)
	s.lift(ctx, k.Scope, k.OwnerID, uuid.UUID{})
	return s.view(ctx, k)
}

// SetLimits replaces a key's limits; nil removes one.
func (s *Service) SetLimits(ctx context.Context, id uuid.UUID, monthly, person *Micros) (KeyView, error) {
	k, err := s.managedKey(ctx, id)
	if err != nil {
		return KeyView{}, err
	}
	if k.MonthlyLimit, k.PersonLimit, err = limitsFor(k.Scope, monthly, person); err != nil {
		return KeyView{}, err
	}
	k.UpdatedAt = s.now()
	ev, err := s.event(ctx, k)
	if err != nil {
		return KeyView{}, err
	}
	if err := s.store.SetLimits(ctx, id, k.MonthlyLimit, k.PersonLimit, k.UpdatedAt, ev); err != nil {
		return KeyView{}, err
	}
	s.record(ctx, audit.AIKeyLimitsSet, k)
	s.lift(ctx, k.Scope, k.OwnerID, uuid.UUID{})
	return s.view(ctx, k)
}

// DeleteKey removes a key; its runs keep their usage.
func (s *Service) DeleteKey(ctx context.Context, id uuid.UUID) error {
	k, err := s.managedKey(ctx, id)
	if err != nil {
		return err
	}
	ev, err := s.event(ctx, k)
	if err != nil {
		return err
	}
	if err := s.store.DeleteKey(ctx, id, ev); err != nil {
		return err
	}
	s.record(ctx, audit.AIKeyDeleted, k)
	return nil
}

func (s *Service) view(ctx context.Context, k Key) (KeyView, error) {
	from, to := monthOf(s.now())
	spent, err := s.spent(ctx, k.ID, nil, from, to)
	return KeyView{Key: k, SpentThisMonth: spent}, err
}

// limitsFor checks that only an organization key has a limit per person.
func limitsFor(scope runs.KeyScope, monthly, person *Micros) (*Micros, *Micros, error) {
	if person != nil && scope != runs.ScopeOrganization {
		return nil, nil, invalid("personLimitUsd", "only on an organization key")
	}
	return monthly, person, nil
}

// seal checks a secret and seals it to the key; it returns its last four
// characters, which is all the API shows of it.
func (s *Service) seal(ctx context.Context, k Key, secret runs.Secret) ([]byte, string, error) {
	plain := string(secret)
	if n := utf8.RuneCountInString(plain); n < 8 || n > maxSecret || !utf8.ValidString(plain) ||
		strings.ContainsFunc(plain, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return nil, "", invalid("key", fmt.Sprintf("8 to %d characters without spaces", maxSecret))
	}
	sealed, err := s.sealer.Seal(ctx, []byte(plain), binding(k)...)
	if err != nil {
		return nil, "", fmt.Errorf("seal key: %w", err)
	}
	runes := []rune(plain)
	return sealed, string(runes[len(runes)-4:]), nil
}

// record notes a change of a key by its ids, provider and limits, never
// the key or its last characters.
func (s *Service) record(ctx context.Context, action audit.Action, k Key) {
	details := map[string]string{"scope": string(k.Scope), "provider": k.Provider}
	if k.Scope != runs.ScopeOrganization {
		details["owner"] = k.OwnerID.String()
	}
	for name, limit := range map[string]*Micros{"monthlyLimitUsd": k.MonthlyLimit, "personLimitUsd": k.PersonLimit} {
		if limit != nil {
			details[name] = limit.Text()
		}
	}
	s.note(ctx, action, "ai-providers/"+k.ID.String(), details)
}

func (s *Service) note(ctx context.Context, action audit.Action, target string, details map[string]string) {
	p, _ := identity.PrincipalFrom(ctx) // every caller checked it
	s.audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

func invalid(field, want string) error {
	return fmt.Errorf("%w: %s: %s", assistant.ErrInvalidInput, field, want)
}
