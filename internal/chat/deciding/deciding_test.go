// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package deciding_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/deciding"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// rooms are the caller's conversations, one a page, with whether they may
// post there.
type rooms struct {
	ids   []uuid.UUID
	posts map[uuid.UUID]bool
	// sealed is the end-to-end encrypted one.
	sealed uuid.UUID
	asked  int
}

func (r *rooms) MyChannels(_ context.Context, after uuid.UUID, _ int, _ *uuid.UUID) (chat.Page[chat.ChannelView], error) {
	i := slices.Index(r.ids, after) + 1
	page := chat.Page[chat.ChannelView]{Items: []chat.ChannelView{{ID: r.ids[i]}}}
	if i < len(r.ids)-1 {
		page.Next = r.ids[i]
	}
	return page, nil
}

func (r *rooms) CanPost(_ context.Context, channelID uuid.UUID, _ chat.NewMessage) error {
	r.asked++
	if channelID == r.sealed {
		return chat.ErrEncrypted
	}
	if !r.posts[channelID] {
		return chat.ErrForbidden
	}
	return nil
}

// What waits where the caller only reads takes no place on their page, and
// they are asked for once per conversation.
func TestWaitingPagesThroughWhatTheCallerDecides(t *testing.T) {
	reads, posts, elsewhere := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	r := &rooms{ids: []uuid.UUID{reads, posts}, posts: map[uuid.UUID]bool{posts: true, elsewhere: true}}
	at := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	var all, want []deciding.Key
	for i := range 9 {
		k := deciding.Key{ChannelID: []uuid.UUID{reads, posts, elsewhere}[i%3], At: at.Add(time.Duration(i) * time.Minute), ID: uuid.NewV7()}
		all = append(all, k)
		if k.ChannelID == posts {
			want = append(want, k)
		}
	}
	kept := func(_ context.Context, channels []uuid.UUID, afterAt time.Time, _ uuid.UUID, limit int) ([]deciding.Key, error) {
		var out []deciding.Key
		for _, k := range all {
			if slices.Contains(channels, k.ChannelID) && k.At.After(afterAt) && len(out) < limit {
				out = append(out, k)
			}
		}
		return out, nil
	}
	self := func(k deciding.Key) deciding.Key { return k }
	list := func(p identity.Principal, after deciding.Key, limit int) []deciding.Key {
		t.Helper()
		got, err := deciding.Waiting(t.Context(), r, p, after, limit, kept, self)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := list(identity.Principal{}, deciding.Key{}, 2)
	if !slices.Equal(first, want[:2]) || r.asked != 2 {
		t.Errorf("first page %+v after %d questions, want %+v", first, r.asked, want[:2])
	}
	if rest := list(identity.Principal{}, deciding.Key{At: first[1].At, ID: first[1].ID}, 2); !slices.Equal(rest, want[2:]) {
		t.Errorf("the rest %+v, want %+v", rest, want[2:])
	}
	if got := list(identity.Principal{}, deciding.Key{ChannelID: reads}, 5); len(got) != 0 {
		t.Errorf("where they only read: %+v", got)
	}
	r.sealed = reads
	if got := list(identity.Principal{}, deciding.Key{}, 9); !slices.Equal(got, want) {
		t.Errorf("beside an encrypted conversation: %+v, want %+v", got, want)
	}
	limited := identity.Principal{KeyID: uuid.NewV7(), Channels: []uuid.UUID{elsewhere}}
	if got := list(limited, deciding.Key{ChannelID: posts}, 5); len(got) != 0 {
		t.Errorf("a key that does not reach it: %+v", got)
	}
}
