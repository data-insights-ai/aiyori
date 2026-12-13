// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package contract

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// relayedCases are what a relayed.Store holds of the copies of messages
// from the other side of a shared channel.
var relayedCases = cases{
	{"a copy is found by its origin, changed and loses its author's name", copies},
	{"a copy retention deleted is remembered until forgotten", expiredOrigins},
}

// relay stores a copy, posted by the channel's peer account, of a message
// eve wrote on the other side.
func relay(t *testing.T, s Store, channelID, peer, eve uuid.UUID, minute int) chat.Message {
	t.Helper()
	m := chat.Message{ID: uuid.NewV7(), ChannelID: channelID, AuthorID: peer, CreatedAt: at(minute),
		Origin: chat.Origin{ID: uuid.NewV7(), AuthorID: eve, AuthorName: "Eve", ChangedAt: at(minute)}}
	if err := s.InsertMessage(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

func copies(t *testing.T, s Store) {
	ctx, ada, peer, eve := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	c, other := channel(t, s, chat.KindPublic, "shared", ada, 1), channel(t, s, chat.KindPublic, "other", ada, 1)
	first, second := relay(t, s, c.ID, peer, eve, 2), relay(t, s, c.ID, peer, eve, 3)
	elsewhere := relay(t, s, other.ID, peer, eve, 4)
	if got, err := s.MessageByOrigin(ctx, c.ID, first.Origin.ID); err != nil || got.ID != first.ID {
		t.Errorf("by origin: %+v, %v", got, err)
	}
	if _, err := s.MessageByOrigin(ctx, other.ID, first.Origin.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("by origin in another channel: %v", err)
	}
	if err := s.SetOriginChangedAt(ctx, first.ID, at(5)); err != nil {
		t.Fatal(err)
	}
	if got := must(s.MessageByID(ctx, first.ID))(t); !got.Origin.ChangedAt.Equal(at(5)) {
		t.Errorf("changed at: %+v", got.Origin)
	}
	if n, err := s.ForgetOriginAuthor(ctx, c.ID, peer, eve); err != nil || n != 2 {
		t.Errorf("forgotten in: %d, %v", n, err)
	}
	for _, m := range []chat.Message{first, second} {
		if got := must(s.MessageByID(ctx, m.ID))(t).Origin; got.AuthorID != (uuid.UUID{}) || got.AuthorName != "" || got.ID != m.Origin.ID {
			t.Errorf("a copy without its author: %+v", got)
		}
	}
	if got := must(s.MessageByID(ctx, elsewhere.ID))(t).Origin; got.AuthorName != "Eve" {
		t.Errorf("the copy in another channel keeps its author: %+v", got)
	}
}

func expiredOrigins(t *testing.T, s Store) {
	ctx, ada, peer, eve := t.Context(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	c := channel(t, s, chat.KindPublic, "shared", ada, 1)
	copied := relay(t, s, c.ID, peer, eve, 2)
	if expired := must(s.OriginExpired(ctx, c.ID, copied.Origin.ID))(t); expired {
		t.Error("a live copy expired")
	}
	if _, err := s.DeleteThreads(ctx, []uuid.UUID{copied.ID}, at(3)); err != nil {
		t.Fatal(err)
	}
	if expired := must(s.OriginExpired(ctx, c.ID, copied.Origin.ID))(t); !expired {
		t.Error("a copy retention deleted is not remembered")
	}
	if err := s.DeleteExpiredOrigins(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if expired := must(s.OriginExpired(ctx, c.ID, copied.Origin.ID))(t); expired {
		t.Error("forgotten, still expired")
	}
}
