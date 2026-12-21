// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// channelsPage is the page size Waiting reads the caller's conversations
// with.
const channelsPage = 200

// Waiting lists up to limit proposals that wait for the caller, a person
// who may post in their channels, oldest first behind the entry created
// at afterAt with afterID, in channelID when it is not zero (notify's
// listProposals). Anyone else, and a key without memory:read, lists none.
func (s *Service) Waiting(ctx context.Context, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]memory.Entry, error) {
	p, err := s.Person(ctx)
	if errors.Is(err, memory.ErrForbidden) {
		return nil, nil
	}
	if err != nil || !p.Allows(identity.ScopeMemoryRead) {
		return nil, err
	}
	channels, err := s.channelsOf(ctx, p, channelID)
	if err != nil || len(channels) == 0 {
		return nil, err
	}
	// Where the caller may not post is dropped before the page is cut: a
	// short page says none follow (waiting.Source).
	keeps := map[uuid.UUID]bool{}
	var out []memory.Entry
	for len(out) < limit {
		entries, err := s.Store.ProposalsIn(ctx, channels, afterAt, afterID, limit)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			posts, err := s.posts(ctx, keeps, e.ChannelID)
			if err != nil {
				return nil, err
			}
			if posts && len(out) < limit {
				out = append(out, e)
			}
		}
		if len(entries) < limit {
			break
		}
		last := entries[len(entries)-1]
		afterAt, afterID = last.CreatedAt, last.ID
	}
	return out, nil
}

// posts is whether the caller may post in channelID, asked of chat once
// per channel (known).
func (s *Service) posts(ctx context.Context, known map[uuid.UUID]bool, channelID uuid.UUID) (bool, error) {
	if posts, ok := known[channelID]; ok {
		return posts, nil
	}
	err := s.Chat.CanPost(ctx, channelID, chat.NewMessage{})
	if err != nil && !chat.Unreadable(err) && !errors.Is(err, chat.ErrForbidden) {
		return false, err
	}
	known[channelID] = err == nil
	return err == nil, nil
}

// channelsOf are the conversations the caller is in: channelID alone when
// it is not zero, else every one.
func (s *Service) channelsOf(ctx context.Context, p identity.Principal, channelID uuid.UUID) ([]uuid.UUID, error) {
	if channelID != (uuid.UUID{}) {
		if !p.Reaches(channelID) {
			return nil, nil
		}
		return []uuid.UUID{channelID}, nil
	}
	var out []uuid.UUID
	after := uuid.UUID{}
	for {
		page, err := s.Chat.MyChannels(ctx, after, channelsPage, nil)
		if err != nil {
			return nil, err
		}
		for _, c := range page.Items {
			out = append(out, c.ID)
		}
		if page.Next == (uuid.UUID{}) {
			return out, nil
		}
		after = page.Next
	}
}

// Decides is a proposal the caller decides, a person who may post in its
// channel: one that waits for them, or one automation put in effect
// where the channel acts (docs/explanation/documents-and-polls.md), which no longer waits and is not
// listed but is still confirmed or removed this way. memory.ErrNotFound
// for any other entry, anyone else and a key without memory:read.
func (s *Service) Decides(ctx context.Context, id uuid.UUID) (memory.Entry, error) {
	p, err := s.Person(ctx)
	if errors.Is(err, memory.ErrForbidden) {
		return memory.Entry{}, memory.ErrNotFound
	}
	if err != nil {
		return memory.Entry{}, err
	}
	if !p.Allows(identity.ScopeMemoryRead) {
		return memory.Entry{}, memory.ErrNotFound
	}
	e, err := s.keeper(ctx, id)
	if errors.Is(err, chat.ErrForbidden) {
		return memory.Entry{}, memory.ErrNotFound
	}
	if err != nil {
		return memory.Entry{}, err
	}
	if e.State != memory.StateProposed || !p.Reaches(e.ChannelID) {
		return memory.Entry{}, memory.ErrNotFound
	}
	return e, nil
}

// Accept confirms a proposal that waits for the caller, with their edits
// (Confirm); a key needs memory:write as well.
func (s *Service) Accept(ctx context.Context, id uuid.UUID, edit memory.Change) (memory.Entry, error) {
	if err := s.deciding(ctx, id); err != nil {
		return memory.Entry{}, err
	}
	return s.Confirm(ctx, id, edit)
}

// Reject removes a proposal that waits for the caller (Delete); a key
// needs memory:write as well.
func (s *Service) Reject(ctx context.Context, id uuid.UUID) error {
	if err := s.deciding(ctx, id); err != nil {
		return err
	}
	return s.Delete(ctx, id)
}

func (s *Service) deciding(ctx context.Context, id uuid.UUID) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if _, err := p.Doing(identity.ScopeMemoryWrite); err != nil {
		return err
	}
	_, err = s.Decides(ctx, id)
	return err
}
