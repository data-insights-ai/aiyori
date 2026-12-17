// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A wake no message asked (a follow-up) reads up to its reply, which the
// wake opened, never after it; a thread grant without a thread reads no
// message, not every message outside threads.
func TestAWakesGrantReadsUpToItsReply(t *testing.T) {
	channel := uuid.NewV7()
	before := chat.Message{ID: uuid.NewV7(), ChannelID: channel}
	reply := uuid.NewV7()
	after := chat.Message{ID: uuid.NewV7(), ChannelID: channel}
	wake := chat.Invocation{ChannelID: channel, ReplyID: reply, Grant: chat.Grant{Reach: chat.ReachConversation}}

	if !wake.Reads(before) || wake.Reads(after) || !wake.Reads(chat.Message{ID: reply, ChannelID: channel}) {
		t.Errorf("a conversation grant reads before %v, after %v", wake.Reads(before), wake.Reads(after))
	}
	wake.Grant.Reach = chat.ReachThread
	if wake.Reads(before) {
		t.Error("a thread grant without a thread reads a message outside threads")
	}
	wake.ThreadRootID = before.ID
	inThread := chat.Message{ID: uuid.NewV7(), ChannelID: channel, ThreadRootID: before.ID}
	wake.ReplyID = uuid.NewV7()
	if !wake.Reads(before) || !wake.Reads(inThread) {
		t.Error("a thread grant does not read its thread")
	}
}
