// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package rules_test

import (
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
)

// In an announcement channel a rule's assistant answers only as one of
// its posters; otherwise the rule opens nothing and fails nothing.
func TestARuleOpensNoAnswerOfANonPoster(t *testing.T) {
	h := newHarness(t)
	w := h.world()
	h.create(w.owner, rules.Rule{
		ChannelID: w.channel.ID, AssistantID: w.botID, Name: "alerts", Kind: rules.KindMessage,
		Words: []string{"alert"}, Instruction: alertInstruction,
	})
	if _, err := h.chatParts.UpdateChannel(w.owner, w.channel.ID, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement)}); err != nil {
		t.Fatal(err)
	}
	h.posted(h.post(w.owner, w.channel.ID, "ALERT: the disk is full"))
	if jobs := h.ruleJobs(); len(jobs) != 0 {
		t.Fatalf("a non-poster's rule started %d runs", len(jobs))
	}
	if _, err := h.chatParts.SetPosters(w.owner, w.channel.ID, []chat.Poster{{Kind: chat.PosterAccount, ID: w.botID}}); err != nil {
		t.Fatal(err)
	}
	h.posted(h.post(w.owner, w.channel.ID, "ALERT: the disk is full again"))
	if jobs := h.ruleJobs(); len(jobs) != 1 {
		t.Errorf("a poster's rule started %d runs", len(jobs))
	}
}
