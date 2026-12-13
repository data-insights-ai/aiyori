// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package shares_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
)

// The other side posts into a shared announcement channel through its
// share's account, as any account: only once that account is a poster.
func TestASharedAnnouncementChannelTakesWhatItsPostersRelay(t *testing.T) {
	s := shared(t, nil)
	if _, err := s.b.chats.UpdateChannel(s.bCtx, s.bChan.ID, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement)}); err != nil {
		t.Fatal(err)
	}
	refused := s.a.post(s.aCtx, s.aChan.ID, "before it may post")
	deliver(t, s.a, s.aChan.ID, refused.ID)
	if _, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, refused.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Errorf("a relay of no poster was posted: %v", err)
	}
	if _, err := s.b.chats.SetPosters(s.bCtx, s.bChan.ID, []chat.Poster{{Kind: chat.PosterAccount, ID: s.bShare.AccountID}}); err != nil {
		t.Fatal(err)
	}
	taken := s.a.post(s.aCtx, s.aChan.ID, "as a poster")
	deliver(t, s.a, s.aChan.ID, taken.ID)
	if _, err := s.b.chats.MessageByOrigin(s.bCtx, s.bChan.ID, taken.ID); err != nil {
		t.Errorf("a poster's relay: %v", err)
	}
}
