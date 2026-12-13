// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package relayed_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat/mentions"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// A text from outside mentions nobody: every token that would count is
// escaped, and replacing tokens writes names where they stood, leaving
// code alone.
func TestMentionsInARelayedText(t *testing.T) {
	id := uuid.NewV7()
	text := "hi <@" + id.String() + "> and <@channel> but `<@here>`"
	if got := mentions.Escape(text); mentions.OfChannel(got) || got != `hi \<@`+id.String()+`> and \<@channel> but `+"`<@here>`" {
		t.Errorf("escaped %q", got)
	}
	got := mentions.Replace(text, func(token string) string {
		return "@" + map[string]string{id.String(): "Ada", "channel": "channel"}[token]
	})
	if got != "hi @Ada and @channel but `<@here>`" {
		t.Errorf("replaced %q", got)
	}
}

// A relayed message keeps its origin and is found by it; its author's
// name goes when the other side removes them, for its own account only;
// one id is relayed once per channel.
func TestARelayedMessageKeepsItsOrigin(t *testing.T) {
	h := newHarness(t)
	ctx, _ := h.Member()
	c := h.Channel(ctx, "shared", chat.KindPublic)
	peer, peerID := h.Member()
	if _, err := h.Channels.AddMember(ctx, c.ID, peerID); err != nil {
		t.Fatal(err)
	}
	origin := chat.Origin{ID: uuid.NewV7(), AuthorID: uuid.NewV7(), AuthorName: "Grace"}
	m, err := h.Messages.Post(peer, c.ID, chat.NewMessage{Markdown: "hello", Origin: origin})
	if err != nil || !m.Relayed() {
		t.Fatalf("%+v, %v", m, err)
	}
	if _, err := h.Messages.Post(peer, c.ID, chat.NewMessage{Markdown: "again", Origin: origin}); !errors.Is(err, chat.ErrConflict) {
		t.Errorf("relayed twice: %v", err)
	}
	found, err := h.service.MessageByOrigin(ctx, c.ID, origin.ID)
	if err != nil || found.ID != m.ID || found.Markdown != "hello" || found.Origin.AuthorName != "Grace" {
		t.Fatalf("%+v, %v", found, err)
	}
	if err := h.service.ForgetOriginAuthor(ctx, c.ID, origin.AuthorID); err != nil {
		t.Fatal(err)
	}
	if found, _ = h.service.MessageByOrigin(ctx, c.ID, origin.ID); found.Origin.AuthorName != "Grace" {
		t.Error("another account cleared the name")
	}
	if err := h.service.ForgetOriginAuthor(peer, c.ID, origin.AuthorID); err != nil {
		t.Fatal(err)
	}
	if found, _ = h.service.MessageByOrigin(ctx, c.ID, origin.ID); found.Origin.AuthorName != "" || !found.Relayed() {
		t.Errorf("after removal %+v", found.Origin)
	}
}
