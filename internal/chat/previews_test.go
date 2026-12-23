// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package chat_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
)

// previews shows one preview for every message it is asked about.
type previews struct{}

func (previews) Of(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]chat.LinkPreview, error) {
	out := map[uuid.UUID][]chat.LinkPreview{}
	for _, id := range ids {
		out[id] = []chat.LinkPreview{{URL: "https://a.example.com", Title: "A"}}
	}
	return out, nil
}

// Chat shows what its Previews port has with the messages it lists, and
// tells a module where a message's links come from: its author, no
// answer, whether its channel's owners turned previews of new links off,
// and whether they were off when it was posted or last edited; a message
// that is gone gets none.
func TestChatShowsThePreviewsOfItsPort(t *testing.T) {
	h := chattest.NewStack(t)
	h.Service.SetPreviews(previews{})
	ctx, me := h.Member()
	c := h.Channel(ctx, "links", chat.KindPublic)
	m := h.Post(ctx, c.ID, "https://a.example.com")
	page, err := h.History.Messages(ctx, c.ID, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != 1 || len(page.Items[0].Previews) != 1 || page.Items[0].Previews[0].Title != "A" {
		t.Fatalf("%+v, %v", page.Items, err)
	}
	src, err := h.Service.LinkSource(ctx, m.ID)
	if err != nil || src != (chat.LinkSource{AuthorID: me, ChannelPreviews: true}) {
		t.Errorf("a new channel's message: %+v, %v", src, err)
	}
	if _, err := h.Channels.UpdateChannel(ctx, c.ID, channels.ChannelChange{LinkPreviews: new(false)}); err != nil {
		t.Fatal(err)
	}
	src, err = h.Service.LinkSource(ctx, m.ID)
	if err != nil || src.ChannelPreviews || src.NoPreviews {
		t.Errorf("previews turned off after the post: %+v, %v", src, err)
	}
	// The switch is recorded with a post and stays with the message: turned
	// on again, an edit that adds a link does not clear it.
	quiet := h.Post(ctx, c.ID, "https://b.example.com")
	if _, err := h.Channels.UpdateChannel(ctx, c.ID, channels.ChannelChange{LinkPreviews: new(true)}); err != nil {
		t.Fatal(err)
	}
	src, err = h.Service.LinkSource(ctx, quiet.ID)
	if err != nil || !src.NoPreviews || !src.ChannelPreviews {
		t.Errorf("posted while off: %+v, %v", src, err)
	}
	if _, err := h.Messages.Edit(ctx, quiet.ID, new("https://c.example.com")); err != nil {
		t.Fatal(err)
	}
	src, err = h.Service.LinkSource(ctx, quiet.ID)
	if err != nil || !src.NoPreviews {
		t.Errorf("edited once on again: %+v, %v", src, err)
	}
	src, err = h.Service.LinkSource(ctx, uuid.NewV7())
	if err != nil || src != (chat.LinkSource{}) {
		t.Errorf("a message that is gone: %+v, %v", src, err)
	}
}

// Without the modules chat shows no previews, knows no group and passes
// its check; a nil port set by mistake fails it before the role serves.
func TestChatChecksItsPorts(t *testing.T) {
	h := chattest.NewStack(t)
	if err := h.Service.Check(); err != nil {
		t.Errorf("the no-op defaults: %v", err)
	}
	if names, err := h.Service.GroupNames(t.Context(), []uuid.UUID{uuid.NewV7()}); err != nil || len(names) != 0 {
		t.Errorf("names without the groups module: %v, %v", names, err)
	}
	for name, unset := range map[string]func(*chat.Service){
		"Previews": func(s *chat.Service) { s.SetPreviews(nil) },
		"Attached": func(s *chat.Service) { s.SetAttached(nil) },
		"Groups":   func(s *chat.Service) { s.SetGroups(nil) },
		"Holds":    func(s *chat.Service) { s.SetHolds(nil) },
	} {
		h := chattest.NewStack(t)
		unset(h.Service)
		if err := h.Service.Check(); err == nil {
			t.Errorf("a nil %s port passed the check", name)
		}
	}
}
