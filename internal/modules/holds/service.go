// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package holds

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// EventUpdated tells the compliance accounts, each on their own topic,
// that a hold was created, changed or released, or that an export of it
// changed. It names the hold only; the web app refetches.
const EventUpdated = "hold.updated"

// Ports are what the service needs.
type Ports struct {
	Store    Store
	Chats    Chats
	Accounts Accounts
	Audit    Audit
	Now      func() time.Time
}

// Service manages legal holds.
type Service struct{ p Ports }

// NewService builds the service.
func NewService(p Ports) *Service {
	if p.Now == nil {
		p.Now = time.Now
	}
	return &Service{p: p}
}

// Now is the service's clock, which the export part shares.
func (s *Service) Now() time.Time { return s.p.Now() }

// Caller is the compliance account acting, or ErrForbidden.
func Caller(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return identity.Principal{}, err
	}
	if !p.ActsAsCompliance() {
		return identity.Principal{}, ErrForbidden
	}
	return p, nil
}

// Record audits a step of the compliance account p with its reason.
func (s *Service) Record(ctx context.Context, p identity.Principal, action audit.Action, target string, details map[string]string) {
	s.p.Audit.Record(ctx, audit.Entry{Action: action, Target: target, Actor: p.UserID, KeyID: p.KeyID, Details: details})
}

// Target is a hold's path in the audit log.
func Target(id uuid.UUID) string { return "holds/" + id.String() }

// Holds lists holds newest first, older than before.
func (s *Service) Holds(ctx context.Context, before uuid.UUID, limit int) ([]Hold, error) {
	if _, err := Caller(ctx); err != nil {
		return nil, err
	}
	return s.p.Store.Holds(ctx, before, limit)
}

// Hold returns one hold.
func (s *Service) Hold(ctx context.Context, id uuid.UUID) (Hold, error) {
	if _, err := Caller(ctx); err != nil {
		return Hold{}, err
	}
	return s.p.Store.Hold(ctx, id)
}

// Create creates a hold: from its commit, retention, erasures and
// deletions keep what it covers.
func (s *Service) Create(ctx context.Context, d Definition, reason string) (Hold, error) {
	p, err := Caller(ctx)
	if err != nil {
		return Hold{}, err
	}
	now := s.p.Now()
	h := Hold{ID: uuid.NewV7(), CreatedBy: p.UserID, CreatedAt: now, UpdatedAt: now, Version: 1}
	if err := s.define(ctx, &h, d, reason); err != nil {
		return Hold{}, err
	}
	st := s.step(h.ID, StepCreated, p.UserID, reason)
	err = s.change(ctx, h.ID, func(ctx context.Context, tx Store) error {
		if err := tx.InsertHold(ctx, h); err != nil {
			return err
		}
		return tx.InsertStep(ctx, st)
	})
	if err != nil {
		return Hold{}, err
	}
	s.Record(ctx, p, audit.HoldCreated, Target(h.ID), details(h, st))
	return h, nil
}

// Update replaces what an active hold covers, when it is still at
// version; ErrConflict otherwise.
func (s *Service) Update(ctx context.Context, id uuid.UUID, d Definition, version int, reason string) (Hold, error) {
	p, err := Caller(ctx)
	if err != nil {
		return Hold{}, err
	}
	h, err := s.p.Store.Hold(ctx, id)
	if err != nil {
		return Hold{}, err
	}
	if err := s.define(ctx, &h, d, reason); err != nil {
		return Hold{}, err
	}
	h.UpdatedAt, h.Version = s.p.Now(), version+1
	st := s.step(id, StepUpdated, p.UserID, reason)
	err = s.change(ctx, id, func(ctx context.Context, tx Store) error {
		ok, err := tx.UpdateHold(ctx, h, version)
		if err == nil && !ok {
			err = ErrConflict
		}
		if err != nil {
			return err
		}
		return tx.InsertStep(ctx, st)
	})
	if err != nil {
		return Hold{}, err
	}
	s.Record(ctx, p, audit.HoldUpdated, Target(id), details(h, st))
	return h, nil
}

// Release ends a hold: the next retention sweep removes what only it
// kept. A released hold stays, as the record of the matter.
func (s *Service) Release(ctx context.Context, id uuid.UUID, reason string) (Hold, error) {
	p, err := Caller(ctx)
	if err != nil {
		return Hold{}, err
	}
	if err := CheckReason(reason); err != nil {
		return Hold{}, err
	}
	gone, err := s.gone(ctx, id)
	if err != nil {
		return Hold{}, err
	}
	st := s.step(id, StepReleased, p.UserID, reason)
	err = s.change(ctx, id, func(ctx context.Context, tx Store) error {
		ok, err := tx.ReleaseHold(ctx, id, p.UserID, st.At)
		if err == nil && !ok {
			_, err = tx.Hold(ctx, id)
			if err == nil {
				err = ErrConflict
			}
		}
		if err != nil {
			return err
		}
		if err := tx.InsertStep(ctx, st); err != nil {
			return err
		}
		return eraseGone(ctx, tx, gone)
	})
	if errors.Is(err, ErrConflict) {
		// Released already: a release that failed after its commit is
		// finished by releasing again.
		return Hold{}, errors.Join(err, s.eraseGoneSince(ctx, id, nil))
	}
	if err != nil {
		return Hold{}, err
	}
	s.Record(ctx, p, audit.HoldReleased, Target(id), map[string]string{"step": st.ID.String()})
	if err := s.eraseGoneSince(ctx, id, gone); err != nil {
		return Hold{}, fmt.Errorf("the hold is released, but erasing its erased custodians failed: %w", err)
	}
	return s.p.Store.Hold(ctx, id)
}

// change runs write under chat's holds lock, taken exclusively, and tells
// the compliance accounts.
func (s *Service) change(ctx context.Context, id uuid.UUID, write func(context.Context, Store) error) error {
	to, err := s.p.Accounts.ComplianceIDs(ctx)
	if err != nil {
		return err
	}
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.LockHolds(ctx); err != nil {
			return err
		}
		if err := write(ctx, tx); err != nil {
			return err
		}
		return tx.Changed(ctx, id, to)
	})
}

// define checks d and the reason and sets them on h, with the names and
// addresses of its custodians as they are now.
func (s *Service) define(ctx context.Context, h *Hold, d Definition, reason string) error {
	if err := d.check(); err != nil {
		return err
	}
	if err := CheckReason(reason); err != nil {
		return err
	}
	people, err := s.p.Accounts.AccountsOf(ctx, d.Custodians)
	if err != nil {
		return err
	}
	custodians := make([]Custodian, 0, len(d.Custodians))
	for _, id := range d.Custodians {
		i := slices.IndexFunc(people, func(u identity.User) bool { return u.ID == id && u.Kind == identity.KindPerson })
		if i < 0 {
			return invalid("custodians: " + id.String() + " is no person's account")
		}
		custodians = append(custodians, kept(h.Custodians, people[i]))
	}
	channels, err := s.p.Chats.ChannelsByID(ctx, d.Channels)
	if err != nil {
		return err
	}
	if len(channels) != len(d.Channels) || slices.ContainsFunc(channels, func(c chat.Channel) bool { return c.Kind == chat.KindDirect }) {
		return invalid("channels: a channel that does not exist or a direct conversation (hold its people instead)")
	}
	h.Matter, h.Description, h.Custodians, h.Channels, h.From, h.To = d.Matter, d.Description, custodians, slices.Clone(d.Channels), d.From, d.To
	return nil
}

// kept is a custodian as the hold recorded them before, or as their
// account is now when it names them first.
func kept(before []Custodian, u identity.User) Custodian {
	if i := slices.IndexFunc(before, func(c Custodian) bool { return c.PersonID == u.ID }); i >= 0 {
		return before[i]
	}
	return Custodian{PersonID: u.ID, Name: u.DisplayName, Email: u.Email}
}

// details names the step whose reason the hold keeps (Steps), never the
// reason itself: admins read the audit log, only compliance the holds.
func details(h Hold, st Step) map[string]string {
	return map[string]string{
		"step": st.ID.String(), "custodians": strconv.Itoa(len(h.Custodians)), "channels": strconv.Itoa(len(h.Channels)), "version": strconv.Itoa(h.Version),
	}
}

// SearchChannels finds public and private channels by the start of their
// name, for a hold's picker; no membership limits it.
func (s *Service) SearchChannels(ctx context.Context, text string, limit int) ([]chat.Channel, error) {
	if _, err := Caller(ctx); err != nil {
		return nil, err
	}
	return s.p.Chats.ChannelsNamed(ctx, text, limit)
}

// Held implements chat.Holds and compliance.Hold: the holds in force. It
// checks no caller; chat asks inside its removals, after taking the
// holds lock.
func (s *Service) Held(ctx context.Context) (chat.Held, error) {
	active, err := s.p.Store.ActiveHolds(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the legal holds: %w", err)
	}
	out := make(chat.Held, len(active))
	for i, h := range active {
		out[i] = h.Rule()
	}
	return out, nil
}

// Settings returns the organization's settings for holds.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	if _, err := Caller(ctx); err != nil {
		return Settings{}, err
	}
	return s.p.Store.Settings(ctx)
}

// SetSettings changes them.
func (s *Service) SetSettings(ctx context.Context, forbidEncrypted bool, reason string) (Settings, error) {
	p, err := Caller(ctx)
	if err != nil {
		return Settings{}, err
	}
	if err := CheckReason(reason); err != nil {
		return Settings{}, err
	}
	st := s.step(uuid.UUID{}, StepSettingsUpdated, p.UserID, reason)
	set := Settings{EncryptedChannelsForbidden: forbidEncrypted, UpdatedBy: p.UserID, UpdatedAt: st.At}
	err = s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.SaveSettings(ctx, set); err != nil {
			return err
		}
		return tx.InsertStep(ctx, st)
	})
	if err != nil {
		return Settings{}, err
	}
	details := map[string]string{"step": st.ID.String(), "encryptedChannelsForbidden": strconv.FormatBool(forbidEncrypted)}
	s.Record(ctx, p, audit.HoldSettingsUpdated, "holds/settings", details)
	return set, nil
}

// ForbidsEncryptedChannels reports whether a new end-to-end encrypted
// channel is refused now: the organization forbids them while a hold is
// active, and one is. Chat asks it before it creates one (ADR 0006). It
// checks no caller.
func (s *Service) ForbidsEncryptedChannels(ctx context.Context) (bool, error) {
	set, err := s.p.Store.Settings(ctx)
	if err != nil || !set.EncryptedChannelsForbidden {
		return false, err
	}
	active, err := s.p.Store.ActiveHolds(ctx)
	return len(active) > 0, err
}

// Channels reads the channels a hold names, for its answer.
func (s *Service) Channels(ctx context.Context, ids []uuid.UUID) ([]chat.Channel, error) {
	if _, err := Caller(ctx); err != nil {
		return nil, err
	}
	return s.p.Chats.ChannelsByID(ctx, ids)
}

// step is a new step of the hold holdID names (zero: the settings), now.
func (s *Service) step(holdID uuid.UUID, action StepAction, actor uuid.UUID, reason string) Step {
	return Step{ID: uuid.NewV7(), HoldID: holdID, Action: action, ActorID: actor, Reason: reason, At: s.p.Now()}
}

// Steps lists the steps of a hold, or of the settings for zero, with
// their reasons, newest first; for compliance accounts only.
func (s *Service) Steps(ctx context.Context, holdID uuid.UUID) ([]Step, error) {
	if _, err := Caller(ctx); err != nil {
		return nil, err
	}
	if holdID != (uuid.UUID{}) {
		if _, err := s.p.Store.Hold(ctx, holdID); err != nil {
			return nil, err
		}
	}
	return s.p.Store.Steps(ctx, holdID)
}
