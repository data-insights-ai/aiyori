// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package organizing

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/paging"
)

// Saved is a message a person keeps for later; only they see it.
type Saved struct {
	ID      uuid.UUID
	UserID  uuid.UUID
	Message chat.Message
	SavedAt time.Time
}

// SavedView is a save with its message's text, thread and files.
type SavedView struct {
	ID      uuid.UUID
	Message chat.MessageView
	SavedAt time.Time
}

// Save keeps a message the caller may read for later; saving it again
// changes nothing. The caller's other sessions refetch their list.
func (s *Service) Save(ctx context.Context, messageID uuid.UUID) error {
	m, a, err := s.k.Message(ctx, messageID)
	if err != nil {
		return err
	}
	if m.Deleted() {
		return fmt.Errorf("%w: the message is deleted", chat.ErrConflict)
	}
	saved := Saved{ID: uuid.NewV7(), UserID: a.Caller.UserID, Message: m, SavedAt: s.k.Now()}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		added, err := tx.InsertSaved(ctx, saved)
		if err != nil || !added {
			return err
		}
		events.Add(chat.Event{Type: chat.MessageSaved, Topic: chat.UserTopic(a.Caller.UserID), ChannelID: m.ChannelID, MessageID: m.ID})
		return nil
	})
}

// Unsave forgets one of the caller's saves; one that does not exist is
// gone already. It needs no read access, so one may drop a save of a
// channel one left, but a key limited to channels reaches only saves in
// them: any other message is 404 to it.
func (s *Service) Unsave(ctx context.Context, messageID uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	// The channel goes into the event, so the other sessions refetch the
	// message where it shows.
	m, err := s.store.MessageByID(ctx, messageID)
	if err != nil && (p.Limited() || !errors.Is(err, chat.ErrNotFound)) {
		return err
	}
	if !p.Reaches(m.ChannelID) {
		return chat.ErrNotFound
	}
	return chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		removed, err := tx.DeleteSaved(ctx, p.UserID, messageID)
		if err != nil || !removed {
			return err
		}
		events.Add(chat.Event{Type: chat.MessageUnsaved, Topic: chat.UserTopic(p.UserID), ChannelID: m.ChannelID, MessageID: messageID})
		return nil
	})
}

// SavedMessages lists the caller's saves, newest first, older than before
// (the zero UUID for the newest). A save of a message the caller can no
// longer read is left out, so a page may hold fewer than limit.
func (s *Service) SavedMessages(ctx context.Context, before uuid.UUID, limit int) (chat.Page[SavedView], error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return chat.Page[SavedView]{}, err
	}
	if before == (uuid.UUID{}) {
		before = uuid.Max()
	}
	limit = paging.Limit(limit)
	rows, err := s.store.SavedOf(ctx, p.UserID, before, limit+1)
	if err != nil {
		return chat.Page[SavedView]{}, err
	}
	page := chat.PageOf(rows, limit, func(r Saved) uuid.UUID { return r.ID })
	views, err := s.savedViews(ctx, page.Items)
	if err != nil {
		return chat.Page[SavedView]{}, err
	}
	out := make([]SavedView, 0, len(page.Items))
	for _, r := range page.Items {
		if v, ok := views[r.Message.ID]; ok {
			out = append(out, SavedView{ID: r.ID, Message: v, SavedAt: r.SavedAt})
		}
	}
	return chat.Page[SavedView]{Items: out, Next: page.Next}, nil
}

// savedViews reads the saved messages channel by channel, since text is
// read within one channel, and only of channels the caller may read.
func (s *Service) savedViews(ctx context.Context, saves []Saved) (map[uuid.UUID]chat.MessageView, error) {
	byChannel := map[uuid.UUID][]chat.Message{}
	for _, r := range saves {
		byChannel[r.Message.ChannelID] = append(byChannel[r.Message.ChannelID], r.Message)
	}
	views := make(map[uuid.UUID]chat.MessageView, len(saves))
	for channelID, messages := range byChannel {
		a, err := s.k.AccessTo(ctx, channelID)
		if errors.Is(err, chat.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		page, err := s.k.Page(ctx, a.Channel, messages, len(messages))
		if err != nil {
			return nil, err
		}
		for _, v := range page.Items {
			views[v.ID] = v
		}
	}
	return views, nil
}
