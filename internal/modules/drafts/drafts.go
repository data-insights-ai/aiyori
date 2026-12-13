// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package drafts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Place is where a message goes: a channel, or the thread of one of its
// messages (ThreadRootID not zero).
type Place struct {
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
}

// Draft is a message a person started and has not sent: one per place,
// kept on the server so it follows them to every device.
type Draft struct {
	ID     uuid.UUID
	UserID uuid.UUID
	Place
	// Markdown is the full text; a list leaves it empty and gives only
	// the Snippet, so a list of many long drafts stays small.
	Markdown string
	// Snippet is the start of the text, at most SnippetLength characters.
	Snippet   string
	UpdatedAt time.Time
}

// SnippetLength is how many characters of a draft a list shows.
const SnippetLength = 200

// MaxDrafts is how many drafts one person may keep at once.
const MaxDrafts = 500

// SaveDraft keeps the caller's draft for a place they may post to. Text
// that is only white space removes the draft instead; then the result is
// false. The composer saves as one types, so the last save wins. A key
// needs the scope chat:write: a draft is a post being written.
func (s *Service) SaveDraft(ctx context.Context, place Place, markdown string) (Draft, bool, error) {
	p, err := poster(ctx)
	if err != nil {
		return Draft{}, false, err
	}
	if err := reach(p, place.ChannelID); err != nil {
		return Draft{}, false, err
	}
	event := Event{Type: DraftsChanged, UserID: p.UserID, ChannelID: place.ChannelID}
	if strings.TrimSpace(markdown) == "" {
		// Clearing needs no membership: a draft for a channel one has
		// left can still be thrown away.
		return Draft{}, false, s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
			events.add(event)
			return tx.DeleteDraftAt(ctx, p.UserID, place)
		})
	}
	text, err := chat.NormalizeMarkdown(markdown)
	if err != nil {
		return Draft{}, false, err
	}
	if err := s.chat.CanPost(ctx, place.ChannelID, chat.NewMessage{ThreadRootID: place.ThreadRootID}); err != nil {
		return Draft{}, false, err
	}
	d := Draft{ID: uuid.NewV7(), UserID: p.UserID, Place: place, Markdown: text, UpdatedAt: s.now()}
	err = s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
		if err := roomForDraft(ctx, tx, p.UserID, place); err != nil {
			return err
		}
		events.add(event)
		d, err = tx.SaveDraft(ctx, d)
		return err
	})
	return withSnippet(d), err == nil, err
}

// roomForDraft refuses a new draft beyond MaxDrafts; replacing the text
// of one that is there always works.
func roomForDraft(ctx context.Context, tx Store, userID uuid.UUID, place Place) error {
	switch _, err := tx.DraftAt(ctx, userID, place); {
	case err == nil:
		return nil
	case !errors.Is(err, ErrNotFound):
		return err
	}
	n, err := tx.CountDrafts(ctx, userID)
	if err != nil {
		return err
	}
	if n >= MaxDrafts {
		return fmt.Errorf("%w: at most %d drafts at once", ErrConflict, MaxDrafts)
	}
	return nil
}

// DraftAt returns the caller's draft for a place, with its full text:
// what the composer starts from.
func (s *Service) DraftAt(ctx context.Context, place Place) (Draft, error) {
	p, err := caller(ctx)
	if err != nil {
		return Draft{}, err
	}
	if err := reach(p, place.ChannelID); err != nil {
		return Draft{}, err
	}
	d, err := s.store.DraftAt(ctx, p.UserID, place)
	return withSnippet(d), err
}

// DeleteDraft removes one of the caller's drafts. A key needs the scope
// chat:write, as for saving one.
func (s *Service) DeleteDraft(ctx context.Context, id uuid.UUID) error {
	p, err := poster(ctx)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(ctx context.Context, tx Store, events *emitter) error {
		d, err := tx.DeleteDraft(ctx, p.UserID, id)
		if err != nil {
			return err
		}
		if err := reach(p, d.ChannelID); err != nil {
			return err // rolls the delete back
		}
		events.add(Event{Type: DraftsChanged, UserID: p.UserID, ChannelID: d.ChannelID})
		return nil
	})
}

// Drafts lists the caller's drafts, the last edited first, after the
// cursor (empty for the first page), each with its snippet and without
// its full text.
func (s *Service) Drafts(ctx context.Context, cursor string, limit int) (Page, error) {
	l, limit, err := module.ListingOf(ctx, "drafts", cursor, limit, ErrInvalidInput)
	if err != nil {
		return Page{}, err
	}
	drafts, err := s.store.DraftsOf(ctx, l, SnippetLength)
	if err != nil {
		return Page{}, err
	}
	for i := range drafts {
		drafts[i].Snippet, drafts[i].Markdown = drafts[i].Markdown, ""
	}
	return module.KeyPageOf("drafts", drafts, limit, func(d Draft) module.Key { return module.Key{At: d.UpdatedAt, ID: d.ID} }), nil
}

// withSnippet sets the snippet of a draft that has its full text.
func withSnippet(d Draft) Draft {
	if r := []rune(d.Markdown); len(r) > SnippetLength {
		d.Snippet = string(r[:SnippetLength])
	} else {
		d.Snippet = d.Markdown
	}
	return d
}
