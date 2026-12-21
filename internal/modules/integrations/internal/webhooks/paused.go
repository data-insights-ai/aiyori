// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package webhooks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"

	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// A channel owner's webhook acts on its creator's access: when the
// creator's account is disabled or leaves the webhook's channel, the
// webhook pauses, so a token or URL handed out earlier stops posting into
// or reading a channel its creator no longer may. A privileged webhook (an
// admin created it or set its URL) belongs to the workspace and stays, and
// so does one whose enabled creator is an admin when they leave its
// channel: an admin manages every channel's webhooks.

// SourceWebhookPaused is the notification that tells a channel's other
// owners that a webhook paused and waits for one of them to resume it.
const SourceWebhookPaused notify.Source = "webhookPaused"

// SubjectWebhook is a notification's subject kind for a webhook.
const SubjectWebhook = "webhook"

// pausedLine is what its push says.
var pausedLine = notify.Line{
	"en": "A webhook paused in {place}",
	"de": "Ein Webhook pausiert in {place}",
	"es": "Un webhook está en pausa en {place}",
}

// CreatorDisabled pauses the webhooks of a disabled account (it runs for
// identity's account.disabled, without a caller).
func (s *Service) CreatorDisabled(ctx context.Context, creatorID uuid.UUID) error {
	return s.pauseOf(ctx, creatorID, uuid.UUID{})
}

// CreatorLeft pauses the webhooks a person created in a channel they left
// or were removed from (chat's member.removed, without a caller). An
// enabled admin's stay, as in PauseOrphaned: an admin manages every
// channel's webhooks.
func (s *Service) CreatorLeft(ctx context.Context, channelID, creatorID uuid.UUID) error {
	roles, err := s.creators.RolesOf(ctx, []uuid.UUID{creatorID})
	if err != nil {
		return err
	}
	if roles[creatorID] == identity.RoleAdmin {
		return nil
	}
	return s.pauseOf(ctx, creatorID, channelID)
}

// pauseOf pauses creatorID's unprivileged webhooks that work, in the
// channel channelID names or in all; a job that runs again pauses nothing
// more.
func (s *Service) pauseOf(ctx context.Context, creatorID, channelID uuid.UUID) error {
	hooks, err := s.Store.WebhooksCreatedBy(ctx, creatorID)
	if err != nil {
		return err
	}
	for _, i := range hooks {
		if i.Kind == integrations.KindAccount || i.Privileged || i.PausedAt != nil || channelID != (uuid.UUID{}) && i.ChannelID != channelID {
			continue
		}
		paused, err := s.pause(ctx, i)
		if err != nil {
			return err
		}
		if paused {
			s.RecordIntegration(ctx, audit.WebhookPaused, i)
		}
	}
	return nil
}

// pause stores the pause, with whom it tells, and the webhooks' event and
// tells the channel's owners but the creator, in one transaction; false
// when the webhook changed since i was read (resumed, privileged, another
// creator) and stays as it is.
func (s *Service) pause(ctx context.Context, i integrations.Integration) (bool, error) {
	owners, err := s.owners(ctx, i)
	if err != nil {
		return false, err
	}
	// A copied webhook's row pauses for the release before alone, after a
	// rollback: its workflow tells its own owner, and nobody sees the row.
	if i.CopiedAt != nil {
		owners = nil
	}
	paused := false
	// The database keeps microseconds; the notifications' ids derive from
	// the time it keeps, so the resume finds them (pausedRequest).
	at := s.Now().Truncate(time.Microsecond)
	err = s.Store.InTx(ctx, func(ctx context.Context, tx integrations.Store) error {
		var err error
		if paused, err = tx.PauseWebhook(ctx, i.ID, at, owners, i.CreatedBy); err != nil || !paused {
			return err
		}
		if err := tx.Emit(ctx, integrations.WebhooksEvent(i.ChannelID)); err != nil {
			return err
		}
		for _, o := range owners {
			err := tx.Notify(ctx, notify.Request{
				ID: pausedRequest(i.ID, at, o), ChannelID: i.ChannelID,
				Recipients: []notify.Recipient{{UserID: o, Source: SourceWebhookPaused}},
				Subject:    notify.Subject{Kind: SubjectWebhook, ID: i.ID}, Line: pausedLine,
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	return paused, err
}

// ResumeWebhook resumes a paused webhook for an owner of its channel or
// an admin, who becomes its creator: the webhook acts on the resumer's
// access from now on.
func (s *Service) ResumeWebhook(ctx context.Context, id uuid.UUID) (integrations.Integration, error) {
	i, m, err := s.webhook(ctx, id)
	if err != nil {
		return integrations.Integration{}, err
	}
	if i.PausedAt == nil {
		return integrations.Integration{}, fmt.Errorf("%w: the webhook is not paused", integrations.ErrConflict)
	}
	pausedAt, told := *i.PausedAt, i.PauseNotified
	i.PausedAt, i.PauseNotified, i.CreatedBy = nil, nil, m.Caller.UserID
	err = s.Store.InTx(ctx, func(ctx context.Context, tx integrations.Store) error {
		if err := tx.LockUncopied(ctx, i.ID); err != nil {
			return err
		}
		if err := tx.ResumeWebhook(ctx, i.ID, i.CreatedBy); err != nil {
			return err
		}
		// Whom the pause told has nothing left to do, owner or member still
		// or not.
		for _, o := range told {
			err := tx.Notify(ctx, notify.Gone{UserID: o, ChannelID: i.ChannelID, RequestID: pausedRequest(i.ID, pausedAt, o)})
			if err != nil {
				return err
			}
		}
		return tx.Emit(ctx, integrations.WebhooksEvent(i.ChannelID))
	})
	if err != nil {
		return integrations.Integration{}, err
	}
	s.RecordIntegration(ctx, audit.WebhookResumed, i)
	return i, nil
}

// pausedRequest is the notification of the pause at of webhook id for
// owner: one per pause and owner, which the resume settles.
func pausedRequest(id uuid.UUID, at time.Time, owner uuid.UUID) uuid.UUID {
	return notify.DerivedID(id, "webhookPaused "+at.UTC().Format(time.RFC3339Nano), owner)
}

// owners are the owners of the webhook's channel but its creator, read as
// the webhook's account, a member of the channel: who hears of a pause.
func (s *Service) owners(ctx context.Context, i integrations.Integration) ([]uuid.UUID, error) {
	members, err := s.Chat.Members(integrations.AsAccount(ctx, i.AccountID), i.ChannelID)
	if integrations.NotFound(err) {
		return nil, nil
	}
	var out []uuid.UUID
	for _, m := range members {
		if m.Role == chat.RoleOwner && m.UserID != i.CreatedBy {
			out = append(out, m.UserID)
		}
	}
	return out, err
}

// PauseOrphaned pauses the working webhooks whose creator lost the access
// a webhook acts on, and says how many: an account disabled, or one that
// is no admin and no longer a member of the webhook's channel (an admin
// manages every channel's webhooks, ManageChannel, so one who resumed a
// webhook from outside its channel keeps it working). It catches what
// the account.disabled and member.removed jobs missed, a creator who lost access before webhooks paused at all
// or a job discarded after its retries. A webhook whose own account is
// no member any more posts nothing and stays as it is. Each channel's
// members are read once a round, however many webhooks it has.
func (s *Service) PauseOrphaned(ctx context.Context) (int, error) {
	hooks, err := s.Store.WorkingWebhooks(ctx)
	if err != nil || len(hooks) == 0 {
		return 0, err
	}
	creators := make([]uuid.UUID, len(hooks))
	for n, i := range hooks {
		creators[n] = i.CreatedBy
	}
	roles, err := s.creators.RolesOf(ctx, creators)
	if err != nil {
		return 0, err
	}
	// A webhook that fails is tried again next round; the others go on.
	members := map[uuid.UUID]channelMembers{}
	paused := 0
	var errs []error
	for _, i := range hooks {
		ok, err := s.pauseIfOrphaned(ctx, i, roles, members)
		if err != nil {
			errs = append(errs, fmt.Errorf("webhook %s: %w", i.ID, err))
			continue
		}
		if ok {
			s.RecordIntegration(ctx, audit.WebhookPaused, i)
			paused++
		}
	}
	return paused, errors.Join(errs...)
}

// channelMembers is a channel's members as a round read them; err is why
// it could not, which every webhook of the channel then reports.
type channelMembers struct {
	ids []uuid.UUID
	err error
}

// pauseIfOrphaned pauses i if its creator, of roles, lost access
// (PauseOrphaned); true when it paused. members keeps the channels the
// round read.
func (s *Service) pauseIfOrphaned(
	ctx context.Context, i integrations.Integration, roles map[uuid.UUID]identity.Role, members map[uuid.UUID]channelMembers,
) (bool, error) {
	role, enabled := roles[i.CreatedBy]
	if role == identity.RoleAdmin {
		return false, nil
	}
	if enabled {
		m := s.cachedMembers(ctx, i, members)
		// A webhook whose account is no member reads nothing: it stays.
		if m.err != nil || !slices.Contains(m.ids, i.AccountID) || slices.Contains(m.ids, i.CreatedBy) {
			return false, m.err
		}
	}
	return s.pause(ctx, i)
}

// cachedMembers is the members of i's channel as members keeps them, or
// read as i's account; one that is no member leaves the channel for the
// next webhook's account to read.
func (s *Service) cachedMembers(ctx context.Context, i integrations.Integration, members map[uuid.UUID]channelMembers) channelMembers {
	if m, ok := members[i.ChannelID]; ok {
		return m
	}
	m, member := s.membersOf(ctx, i)
	if member {
		members[i.ChannelID] = m
	}
	return m
}

// membersOf reads the members of i's channel as i's account; false when
// that account is no member.
func (s *Service) membersOf(ctx context.Context, i integrations.Integration) (channelMembers, bool) {
	list, err := s.Chat.Members(integrations.AsAccount(ctx, i.AccountID), i.ChannelID)
	if integrations.NotFound(err) {
		return channelMembers{}, false
	}
	if err != nil {
		return channelMembers{err: err}, true
	}
	ids := make([]uuid.UUID, len(list))
	for n, m := range list {
		ids[n] = m.UserID
	}
	return channelMembers{ids: ids}, true
}
