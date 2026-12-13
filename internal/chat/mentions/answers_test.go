// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package mentions_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/mentions"
)

// An assistant's answer mentions members of the channel alone, even of a
// public one that anyone may read, at most MaxAnswerMentions of them,
// and never a group, the channel or its author.
func TestAnAnswerMentionsAFewMembersOnly(t *testing.T) {
	h := chattest.NewStack(t)
	bot, botID := h.Member()
	c := h.Channel(bot, "general", chat.KindPublic)
	_, outsiderID := h.Member()
	text := chattest.Mention(outsiderID) + " " + chattest.Mention(botID) + " <@channel> <@here> <@group:" + uuid.NewV7().String() + ">"
	var members []uuid.UUID
	for range mentions.MaxAnswerMentions + 1 {
		ctx, id := h.Member()
		h.Channels.Join(ctx, c.ID) //nolint:errcheck // the mentions below need it
		members = append(members, id)
		text += " " + chattest.Mention(id)
	}
	a, err := h.Service.Kernel().AccessTo(bot, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	set, err := mentions.New(h.Service, h.Store).OfAnswer(bot, a, text)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(set.People, members[:mentions.MaxAnswerMentions]) || set.Broadcast != "" || len(set.Groups) != 0 {
		t.Errorf("an answer mentions %+v, want the first %d members", set, mentions.MaxAnswerMentions)
	}
}
