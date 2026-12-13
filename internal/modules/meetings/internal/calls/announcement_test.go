// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calls_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/calls"
)

// A reader of an announcement channel starts no call in it: chat refuses
// the card before the tool creates a call nobody would see.
func TestAReaderStartsNoCallInAnAnnouncementChannel(t *testing.T) {
	s := newSetup(t)
	s.connect()
	if _, err := s.chats.UpdateChannel(s.person, s.channel.ID, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement)}); err != nil {
		t.Fatal(err)
	}
	s.data.SetRole(s.channel.ID, s.userID, chat.RoleMember) // the owner steps down to a reader
	if _, err := s.calls.CreateCall(s.person, s.channel.ID, calls.CallInput{}); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a reader's call: %v", err)
	}
	if made := s.tool.Calls(); len(made) != 0 {
		t.Errorf("the tool created %+v", made)
	}
}
