// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import (
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// The model reads a message's cards with its text, and a webhook's
// message of cards only is a turn of its own.
func TestATranscriptReadsCards(t *testing.T) {
	channel, author := uuid.NewV7(), uuid.NewV7()
	card := rich.Card{Title: "Build 42", Fields: []rich.CardField{{Title: "Status", Value: "failed"}}}
	read := WithoutAnswers([]chat.MessageView{
		{ID: uuid.NewV7(), ChannelID: channel, AuthorID: author, Cards: []rich.Card{card}},
		{ID: uuid.NewV7(), ChannelID: channel, AuthorID: author, Cards: []rich.Card{card}, Markdown: "Deployed"},
		{ID: uuid.NewV7(), ChannelID: channel, AuthorID: author, Markdown: "  "},
	})
	if len(read) != 2 {
		t.Fatalf("read %+v", read)
	}
	turns := Transcript(read, RosterOf(nil, channel), uuid.UUID{})
	if turns[0].Text != "Build 42\nStatus: failed" || turns[1].Text != "Deployed\n\nBuild 42\nStatus: failed" {
		t.Errorf("turns %q and %q", turns[0].Text, turns[1].Text)
	}
	if turns[1].Original != "Deployed" {
		t.Errorf("original %q, which a check against the stored message compares", turns[1].Original)
	}
}
