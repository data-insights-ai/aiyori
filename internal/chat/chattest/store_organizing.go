// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chattest

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/organizing"
	"github.com/data-insights-ai/aiyori/internal/chat/presence"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
)

// SetStatus implements chat.Store.
func (s *Store) SetStatus(_ context.Context, st presence.Status) error {
	defer s.lock()()
	s.data.statuses[st.UserID] = st
	return nil
}

// SetStatusIfNone implements chat.Store.
func (s *Store) SetStatusIfNone(_ context.Context, st presence.Status) (bool, error) {
	defer s.lock()()
	if have, ok := s.data.statuses[st.UserID]; ok && (have.Until == nil || have.Until.After(st.UpdatedAt)) {
		return false, nil
	}
	s.data.statuses[st.UserID] = st
	return true, nil
}

// DeleteStatus implements chat.Store.
func (s *Store) DeleteStatus(_ context.Context, userID uuid.UUID) error {
	defer s.lock()()
	delete(s.data.statuses, userID)
	return nil
}

// StatusesOf implements presence.Store.
func (s *Store) StatusesOf(_ context.Context, ids []uuid.UUID, now time.Time) ([]presence.Status, error) {
	defer s.lock()()
	var out []presence.Status
	for _, st := range s.data.statuses {
		if slices.Contains(ids, st.UserID) && (st.Until == nil || st.Until.After(now)) {
			out = append(out, st)
		}
	}
	slices.SortFunc(out, func(a, b presence.Status) int { return a.UserID.Compare(b.UserID) })
	return out, nil
}

// InsertPin implements chat.Store.
func (s *Store) InsertPin(_ context.Context, p organizing.Pin) (bool, error) {
	defer s.lock()()
	if _, ok := s.data.pins[p.Message.ID]; ok {
		return false, nil
	}
	s.data.pins[p.Message.ID] = p
	return true, nil
}

// DeletePin implements chat.Store.
func (s *Store) DeletePin(_ context.Context, messageID uuid.UUID) (bool, error) {
	defer s.lock()()
	_, ok := s.data.pins[messageID]
	delete(s.data.pins, messageID)
	return ok, nil
}

// CountPins implements chat.Store.
func (s *Store) CountPins(_ context.Context, channelID uuid.UUID) (int, error) {
	defer s.lock()()
	n := 0
	for _, p := range s.data.pins {
		if p.Message.ChannelID == channelID {
			n++
		}
	}
	return n, nil
}

// Pins implements chat.Store.
func (s *Store) Pins(_ context.Context, channelID uuid.UUID, limit int) ([]organizing.Pin, error) {
	defer s.lock()()
	var out []organizing.Pin
	for id, p := range s.data.pins {
		m := s.data.messages[id]
		if p.Message.ChannelID == channelID && !m.Deleted() {
			p.Message = m
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b organizing.Pin) int {
		return cmp.Or(b.PinnedAt.Compare(a.PinnedAt), b.Message.ID.Compare(a.Message.ID))
	})
	return out[:min(limit, len(out))], nil
}

// InsertSaved implements chat.Store.
func (s *Store) InsertSaved(_ context.Context, saved organizing.Saved) (bool, error) {
	defer s.lock()()
	key := [2]uuid.UUID{saved.UserID, saved.Message.ID}
	if _, ok := s.data.saved[key]; ok {
		return false, nil
	}
	s.data.saved[key] = saved
	return true, nil
}

// DeleteSaved implements chat.Store.
func (s *Store) DeleteSaved(_ context.Context, userID, messageID uuid.UUID) (bool, error) {
	defer s.lock()()
	key := [2]uuid.UUID{userID, messageID}
	_, ok := s.data.saved[key]
	delete(s.data.saved, key)
	return ok, nil
}

// SavedOf implements chat.Store.
func (s *Store) SavedOf(_ context.Context, userID, before uuid.UUID, limit int) ([]organizing.Saved, error) {
	defer s.lock()()
	var out []organizing.Saved
	for key, saved := range s.data.saved {
		m := s.data.messages[key[1]]
		if key[0] == userID && saved.ID.Compare(before) < 0 && !m.Deleted() {
			saved.Message = m
			out = append(out, saved)
		}
	}
	slices.SortFunc(out, func(a, b organizing.Saved) int { return b.ID.Compare(a.ID) })
	return out[:min(limit, len(out))], nil
}

// SavedAmong implements chat.Store.
func (s *Store) SavedAmong(_ context.Context, userID uuid.UUID, messageIDs []uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for _, id := range messageIDs {
		if _, ok := s.data.saved[[2]uuid.UUID{userID, id}]; ok {
			out = append(out, id)
		}
	}
	return out, nil
}

// SharingWith implements presence.Store.
func (s *Store) SharingWith(_ context.Context, userID uuid.UUID, ids []uuid.UUID, reach presence.Reach) ([]uuid.UUID, error) {
	defer s.lock()()
	var out []uuid.UUID
	for key := range s.data.members {
		channel, person := key[0], key[1]
		if !slices.Contains(ids, person) || slices.Contains(out, person) || reach.Limited && !slices.Contains(reach.Channels, channel) {
			continue
		}
		if _, mine := s.data.members[[2]uuid.UUID{channel, userID}]; mine {
			out = append(out, person)
		}
	}
	return out, nil
}

// CoMembers implements chat.Store.
func (s *Store) CoMembers(_ context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	defer s.lock()()
	mine := map[uuid.UUID]bool{}
	for key := range s.data.members {
		if key[1] == userID {
			mine[key[0]] = true
		}
	}
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for key := range s.data.members {
		if mine[key[0]] && !seen[key[1]] {
			seen[key[1]] = true
			out = append(out, key[1])
		}
	}
	return out, nil
}

// poster is a channel's poster with when it was named.
type poster struct {
	chat.Poster
	at time.Time
}

// ChannelPosters implements chat.Store.
func (s *Store) ChannelPosters(_ context.Context, channelID uuid.UUID) ([]chat.Poster, error) {
	defer s.lock()()
	var out []chat.Poster
	for _, p := range s.data.posters[channelID] {
		out = append(out, p.Poster)
	}
	return out, nil
}

// SetChannelPosters implements channels.Store; the slice is replaced, so
// a transaction's copy of the map never shares it.
func (s *Store) SetChannelPosters(_ context.Context, channelID uuid.UUID, posters []chat.Poster, at time.Time) error {
	defer s.lock()()
	old := s.data.posters[channelID]
	var out []poster
	for _, p := range old {
		if slices.Contains(posters, p.Poster) {
			out = append(out, p)
		}
	}
	for _, p := range posters {
		if !slices.ContainsFunc(out, func(o poster) bool { return o.ID == p.ID }) {
			out = append(out, poster{Poster: p, at: at})
		}
	}
	s.data.posters[channelID] = out
	return nil
}

// ForgetPoster implements channels.Store.
func (s *Store) ForgetPoster(_ context.Context, p chat.Poster) ([]uuid.UUID, error) {
	defer s.lock()()
	var channels []uuid.UUID
	for id, list := range s.data.posters {
		kept := slices.DeleteFunc(slices.Clone(list), func(o poster) bool { return o.Poster == p })
		if len(kept) < len(list) {
			s.data.posters[id] = kept
			channels = append(channels, id)
		}
	}
	slices.SortFunc(channels, uuid.UUID.Compare)
	return channels, nil
}

// postingOf is the channels naming userID as a poster, for the export;
// the caller holds the lock.
func (s *Store) postingOf(userID uuid.UUID) []records.PosterMark {
	var out []records.PosterMark
	for id, list := range s.data.posters {
		for _, p := range list {
			if p.Poster == (chat.Poster{Kind: chat.PosterAccount, ID: userID}) {
				out = append(out, records.PosterMark{ChannelID: id, Since: p.at})
			}
		}
	}
	slices.SortFunc(out, func(a, b records.PosterMark) int { return a.ChannelID.Compare(b.ChannelID) })
	return out
}
