// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package previews

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// Changed makes the links of a message's current text its previews, once
// the outbox relay told of its post, edit or answer: none in an end-to-end
// encrypted channel, for an assistant's answer or for a message that is
// gone. Where the workspace, the channel or the author turned previews
// off (fetching), a new link is stored as failed and never fetched, and
// the previews the message has stay. The relay may tell a change more
// than once, late and while another job of the same message runs. A job
// reads the text, stores its links under the message's lock (Store.Lock)
// and reads the text again after the commit: one that changed meanwhile
// is stored anew, and the worker is woken only for the links of the text
// as it is now, so a link an edit took away is never fetched. A link the
// message had keeps its row.
func (s *Service) Changed(ctx context.Context, m Message) error {
	// An assistant's answer gets none: a link in it could carry out what
	// the assistant read (a mail, a file) to whoever the link names,
	// steered by what it read.
	src, err := s.p.Chat.LinkSource(ctx, m.ID)
	if err != nil || src.Answer {
		return err
	}
	fetch, err := s.fetching(ctx, src)
	if err != nil {
		return err
	}
	text, err := s.text(ctx, m)
	for range maxRounds {
		if err != nil {
			break
		}
		links := linksOf(text, s.ownHost)
		if err = s.store(ctx, m, links, fetch); err != nil {
			break
		}
		stored := text
		if text, err = s.text(ctx, m); err != nil || text != stored {
			continue
		}
		// The worker is woken only for the links of the text as it is
		// now, while previews are fetched: not for a link an edit, a
		// deletion or encryption took away while this job stored.
		if !fetch || len(links) == 0 {
			return nil
		}
		s.p.Wake()
		return nil
	}
	if errors.Is(err, ErrGone) {
		return nil
	}
	if err == nil {
		// River runs the job again; the latest edit's own job follows too.
		err = fmt.Errorf("previews: the text of %s changed %d times while its links were stored", m.ID, maxRounds)
	}
	return err
}

// maxRounds bounds how often a job stores the links of a text that
// changed again meanwhile.
const maxRounds = 3

// store makes links the message's previews, under its lock; new ones are
// fetched only when fetch.
func (s *Service) store(ctx context.Context, m Message, links []string, fetch bool) error {
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.Lock(ctx, m.ID); err != nil {
			return err
		}
		return tx.Replace(ctx, m, links, s.p.Now(), fetch)
	})
}

// Deleted takes a deleted message's previews, under the message's lock.
func (s *Service) Deleted(ctx context.Context, m Message) error {
	return s.p.Store.InTx(ctx, func(ctx context.Context, tx Store) error {
		if err := tx.Lock(ctx, m.ID); err != nil {
			return err
		}
		return tx.Replace(ctx, m, nil, s.p.Now(), false)
	})
}

// text is a message's current text, "" when it is gone, deleted or in an
// end-to-end encrypted channel.
func (s *Service) text(ctx context.Context, m Message) (string, error) {
	bodies, err := s.p.Chat.Bodies(ctx, m.ChannelID, []uuid.UUID{m.ID})
	if errors.Is(err, chat.ErrEncrypted) || errors.Is(err, chat.ErrNotFound) {
		return "", nil
	}
	return bodies[m.ID], err
}

// Hears are chat's events the module reacts to (module.Provides.Hears),
// each run as a job on the module's own queue: a message posted, edited
// or deleted.
// Each names the message by its ids; a job that runs twice changes
// nothing more.
func (s *Service) Hears() map[chat.EventType]func(ctx context.Context, payload []byte) error {
	changed := s.heard(s.Changed)
	return map[chat.EventType]func(context.Context, []byte) error{
		chat.MessagePosted: changed, chat.MessageEdited: changed, chat.MessageDeleted: s.heard(s.Deleted),
	}
}

// heard reads the message an event names and hands it to then.
func (s *Service) heard(then func(context.Context, Message) error) func(context.Context, []byte) error {
	return func(ctx context.Context, payload []byte) error {
		var ids struct {
			ChannelID    uuid.UUID `json:"channelId"`
			MessageID    uuid.UUID `json:"messageId"`
			ThreadRootID uuid.UUID `json:"threadRootId"`
		}
		if err := json.Unmarshal(payload, &ids); err != nil || ids.MessageID == (uuid.UUID{}) {
			return fmt.Errorf("previews: an event without messageId: %w", err)
		}
		return then(ctx, Message{ID: ids.MessageID, ChannelID: ids.ChannelID, ThreadRootID: ids.ThreadRootID})
	}
}
