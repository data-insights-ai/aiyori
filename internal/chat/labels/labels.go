// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package labels is channel labels (docs/explanation/workflows.md, "A label as a place"):
// admins keep the set of labels, a channel's owners and admins put them
// on the channel and take them off, and a workspace workflow that names a
// label reaches every channel with it. It builds on chat's kernel.
package labels

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// MaxLabels is how many labels a workspace has at most: the set is meant
// for kinds of channels, and every reader lists it whole.
const MaxLabels = 100

// maxName is the longest name of a label, in characters.
const maxName = 40

// Service is the channel labels.
type Service struct {
	k     chat.Kernel
	store Store
}

// New builds the part on chat's core and store.
func New(core *chat.Service, store Store) *Service {
	return &Service{k: core.Kernel(), store: store}
}

// Labels are every label, by name, for whoever is signed in but a guest.
func (s *Service) Labels(ctx context.Context) ([]Label, error) {
	if err := insider(ctx); err != nil {
		return nil, err
	}
	return s.store.Labels(ctx)
}

// Label is one label, for whoever is signed in but a guest.
func (s *Service) Label(ctx context.Context, id uuid.UUID) (Label, error) {
	if err := insider(ctx); err != nil {
		return Label{}, err
	}
	return s.store.Label(ctx, id)
}

// insider is the caller unless a guest, who sees only the channels of
// its invitation and not how the workspace sorts its channels (docs/explanation/guests.md).
func insider(ctx context.Context) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if p.Guest() {
		return chat.ErrForbidden
	}
	return nil
}

// Create adds a label, an admin's; its name is unique ignoring case.
func (s *Service) Create(ctx context.Context, name string) (Label, error) {
	p, err := admin(ctx)
	if err != nil {
		return Label{}, err
	}
	l := Label{ID: uuid.NewV7(), CreatedAt: s.k.Now()}
	if l.Name, err = labelName(name); err != nil {
		return Label{}, err
	}
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		// Two creates at once each count under the lock, so neither adds a
		// label past the cap behind the other's back.
		if err := tx.LockLabels(ctx); err != nil {
			return err
		}
		n, err := tx.CountLabels(ctx)
		if err != nil {
			return err
		}
		if n >= MaxLabels {
			return fmt.Errorf("%w: at most %d labels", chat.ErrConflict, MaxLabels)
		}
		if err := tx.InsertLabel(ctx, l); err != nil {
			return err
		}
		events.Add(setChanged(l.ID))
		return nil
	})
	if err != nil {
		return Label{}, err
	}
	s.k.Record(ctx, p, audit.LabelCreated, target(l.ID), nil)
	return l, nil
}

// Rename gives a label another name, an admin's; the channels keep it.
func (s *Service) Rename(ctx context.Context, id uuid.UUID, name string) (Label, error) {
	p, err := admin(ctx)
	if err != nil {
		return Label{}, err
	}
	if name, err = labelName(name); err != nil {
		return Label{}, err
	}
	var l Label
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		if err := tx.RenameLabel(ctx, id, name); err != nil {
			return err
		}
		var err error
		l, err = tx.Label(ctx, id)
		events.Add(setChanged(id))
		return err
	})
	if err != nil {
		return Label{}, err
	}
	s.k.Record(ctx, p, audit.LabelRenamed, target(id), nil)
	return l, nil
}

// Delete deletes a label, an admin's, and takes it off every channel,
// each of which hears it as a label taken off.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := admin(ctx)
	if err != nil {
		return err
	}
	var channels []uuid.UUID
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		// Locked first, so no channel gets the label between taking it off
		// the channels and deleting it (LabelForKeyShare).
		if _, err := tx.LabelForUpdate(ctx, id); err != nil {
			return err
		}
		var err error
		if channels, err = tx.DeleteLabel(ctx, id); err != nil {
			return err
		}
		events.Add(setChanged(id))
		for _, channelID := range channels {
			events.Add(onChannel(channelID, id))
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.k.Record(ctx, p, audit.LabelDeleted, target(id), map[string]string{"channels": strconv.Itoa(len(channels))})
	return nil
}

// OfChannel are a channel's labels, for whoever reads the channel.
func (s *Service) OfChannel(ctx context.Context, channelID uuid.UUID) ([]Label, error) {
	if _, err := s.k.AccessTo(ctx, channelID); err != nil {
		return nil, err
	}
	return s.store.LabelsOfChannel(ctx, channelID)
}

// Add puts a label on a channel, its owners' or an admin's act; putting it
// on again changes nothing.
func (s *Service) Add(ctx context.Context, channelID, labelID uuid.UUID) error {
	return s.change(ctx, channelID, labelID, true)
}

// Remove takes a label off a channel, its owners' or an admin's act; one
// that is not on it stays off.
func (s *Service) Remove(ctx context.Context, channelID, labelID uuid.UUID) error {
	return s.change(ctx, channelID, labelID, false)
}

func (s *Service) change(ctx context.Context, channelID, labelID uuid.UUID, on bool) error {
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return err
	}
	if err := mayLabel(a); err != nil {
		return err
	}
	var changed bool
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		// Held, so an archiving waits for the change or is seen here.
		c, err := tx.ChannelForKeyShare(ctx, channelID)
		if err != nil {
			return err
		}
		a.Channel = c
		if err := mayLabel(a); err != nil {
			return err
		}
		if on {
			if _, err := tx.LabelForKeyShare(ctx, labelID); err != nil {
				return err
			}
			changed, err = tx.AddChannelLabel(ctx, channelID, labelID, s.k.Now())
		} else {
			changed, err = tx.RemoveChannelLabel(ctx, channelID, labelID)
		}
		if changed {
			events.Add(onChannel(channelID, labelID))
		}
		return err
	})
	if err != nil || !changed {
		return err
	}
	action := audit.ChannelLabelRemoved
	if on {
		action = audit.ChannelLabelAdded
	}
	s.k.Record(ctx, a.Caller, action, chat.ChannelTarget(channelID), map[string]string{"label": labelID.String()})
	return nil
}

// mayLabel is a channel's owner or an admin, never in a direct
// conversation, nor in an archived channel, which changes no more.
func mayLabel(a chat.Access) error {
	if err := a.Manage(); err != nil {
		return err
	}
	if a.Channel.Archived() {
		return chat.ErrArchived
	}
	return nil
}

// admin is the caller when they act as an admin.
func admin(ctx context.Context) (identity.Principal, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return p, err
	}
	if !p.ActsAsAdmin() {
		return p, chat.ErrForbidden
	}
	return p, nil
}

// labelName is raw without the spaces around it: 1 to 40 characters, no
// control characters.
func labelName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(name)
	if n == 0 || n > maxName || !chat.PlainText(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("%w: name: 1 to %d characters", chat.ErrInvalidInput, maxName)
	}
	return name, nil
}

// target is a label as an audit target.
func target(id uuid.UUID) string { return "labels/" + id.String() }

// setChanged tells everyone signed in that the set of labels changed.
func setChanged(id uuid.UUID) chat.Event {
	return chat.Event{Type: chat.LabelsChanged, Topic: chat.PublicChannels, LabelID: id}
}

// onChannel tells the channel's readers that a label was put on it or
// taken off.
func onChannel(channelID, labelID uuid.UUID) chat.Event {
	ev := chat.ChannelEvent(chat.ChannelLabelsChanged, channelID)
	ev.LabelID = labelID
	return ev
}
