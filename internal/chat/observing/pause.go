// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package observing

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// forBilling reports whether billing refused the observer.
func forBilling(p chat.ObservePause) bool {
	return p.Reason == chat.PauseSpendingLimit || p.Reason == chat.PauseBilling
}

// PauseObserving records that the channel's observer reads nothing until
// p.Until (internal/modules/assistant decides it): new messages enqueue no
// observer's job meanwhile, and channel.updated tells readers, whose
// header shows the pause and its reason. It ends on its own. Only the
// observer calls it, as itself, while the channel is in observe mode; a
// pause that ends sooner than the one recorded changes nothing. A pause
// for billing whose RefusedAt is not after the channel's last lift
// changes nothing either, since that lift may have made the call payable. A pause
// for billing asks notify to tell each of admins, the workspace's admins
// the caller names, once per channel, reason and month (ids only).
func (s *Service) PauseObserving(ctx context.Context, channelID uuid.UUID, p chat.ObservePause, admins []uuid.UUID) error {
	switch p.Reason {
	case chat.PauseCap, chat.PauseSpendingLimit, chat.PauseBilling:
	default:
		return fmt.Errorf("%w: reason: cap, spendingLimit or billing", chat.ErrInvalidInput)
	}
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return err
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		c, err := tx.ChannelForUpdate(ctx, channelID)
		if err != nil {
			return err
		}
		if c.AssistantMode != chat.AssistantObserve || c.ObserverID != a.Caller.UserID {
			return chat.ErrForbidden
		}
		if forBilling(p) && !p.RefusedAt.After(c.ObservePauseLiftedAt) {
			// A key or limit changed after billing refused: it may pay now.
			return nil
		}
		if err := s.tellAdmins(ctx, tx, c, p.Reason, admins); err != nil {
			return err
		}
		if !p.Until.After(c.ObservePause.Until) {
			return nil
		}
		events.Add(chat.ChannelEvent(chat.ChannelUpdated, c.ID))
		return tx.SetObservePause(ctx, c.ID, p)
	})
}

// SourceObserverPaused is the notification that the observer of a channel
// paused because billing refused its calls; the workspace's admins hear
// of it, and the owners of a private channel none of them is a member of.
const SourceObserverPaused notify.Source = "observerPaused"

// pausedLine is what its push says.
var pausedLine = notify.Line{
	"en": "An assistant paused in {place}",
	"de": "Ein Assistent pausiert in {place}",
	"es": "Un asistente está en pausa en {place}",
}

// tellAdmins asks notify to tell each admin of a pause for billing, and
// the owners of a private channel no admin is a member of, under an id of
// the channel, the reason, the month and the person, so each hears of it
// once a month however often the observer pauses.
func (s *Service) tellAdmins(ctx context.Context, tx Store, c chat.Channel, reason chat.PauseReason, admins []uuid.UUID) error {
	if reason == chat.PauseCap {
		return nil
	}
	told, err := toTell(ctx, tx, c, admins)
	if err != nil {
		return err
	}
	purpose := "observerPaused " + string(reason) + " " + s.k.Now().UTC().Format("2006-01")
	for _, admin := range told {
		err := tx.Notify(ctx, notify.Request{
			ID: notify.DerivedID(c.ID, purpose, admin), ChannelID: c.ID, ActorID: c.ObserverID,
			Recipients: []notify.Recipient{{UserID: admin, Source: SourceObserverPaused}}, Line: pausedLine,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// toTell is who hears of a pause for billing: the admins, who may read a
// public channel and a private one they are members of, and the owners of
// a private channel none of them is a member of, who would otherwise not
// learn why its observer is quiet.
func toTell(ctx context.Context, tx Store, c chat.Channel, admins []uuid.UUID) ([]uuid.UUID, error) {
	if c.Kind != chat.KindPrivate {
		return admins, nil
	}
	members, err := tx.MembersOfChannel(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(members, func(m chat.Member) bool { return slices.Contains(admins, m.UserID) }) {
		return admins, nil
	}
	told := slices.Clone(admins)
	for _, m := range members {
		if m.Role == chat.RoleOwner {
			told = append(told, m.UserID)
		}
	}
	return told, nil
}

// LiftBillingPauses ends the pauses for billing (spendingLimit, billing)
// that hold now, of the channel channelID names and the observer
// observerID names, zero for any: billing calls it when a key, a limit or
// the policy changes that could pay for them, so an observer reads again
// at once instead of waiting out a month. Each channel gets
// channel.updated. Any signed-in caller may: it only ends a pause, and
// billing checks the next call again, which pauses anew if it still
// cannot pay. A pause at a cap stays.
func (s *Service) LiftBillingPauses(ctx context.Context, channelID, observerID uuid.UUID) error {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return err
	}
	paused, err := s.store.ChannelsPausedForBilling(ctx, s.k.Now())
	if err != nil {
		return err
	}
	for _, c := range paused {
		if (channelID != uuid.UUID{} && c.ID != channelID) || (observerID != uuid.UUID{} && c.ObserverID != observerID) {
			continue
		}
		if err := s.liftBillingPause(ctx, c.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) liftBillingPause(ctx context.Context, channelID uuid.UUID) error {
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		c, err := tx.ChannelForUpdate(ctx, channelID)
		if err != nil || !forBilling(c.ObservePause) || !c.ObservePause.Paused(s.k.Now()) {
			return err
		}
		events.Add(chat.ChannelEvent(chat.ChannelUpdated, c.ID))
		return tx.LiftObservePause(ctx, c.ID, s.k.Now())
	})
}

// EndObserving puts every channel the account observes back to answering
// mentions, each in a transaction of its own with channel.updated, once
// identity disabled it, alone or with its owner (account.disabled). It is
// no request of a person; the api's relay calls it, again when it fails,
// and a channel already back does nothing.
func (s *Service) EndObserving(ctx context.Context, userID uuid.UUID) error {
	channels, err := s.store.ChannelsObservedBy(ctx, userID)
	if err != nil {
		return fmt.Errorf("observed channels: %w", err)
	}
	for _, observed := range channels {
		err := chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
			c, err := tx.ChannelForUpdate(ctx, observed.ID)
			if err != nil {
				return err
			}
			return DropObserver(ctx, tx, events, c, userID)
		})
		if err != nil {
			return fmt.Errorf("end observing %s: %w", observed.ID, err)
		}
	}
	return nil
}
