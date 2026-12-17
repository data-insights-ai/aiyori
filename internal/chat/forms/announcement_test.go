// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package forms_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest/assistants"
	"github.com/data-insights-ai/aiyori/internal/chat/rich"
)

// A reader of an announcement channel answers the form a poster asks of
// it, but posts none of its own.
func TestReadersAnswerAFormButPostNone(t *testing.T) {
	a := assistants.NewAnswers(t)
	_, err := a.Channels.UpdateChannel(a.Ada, a.General, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement), ReaderReplies: new(false)})
	if err != nil {
		t.Fatal(err)
	}
	m := postForm(t, a, chat.NewInteraction{})
	values := map[string]rich.FieldValue{"reason": {Text: "tested"}, "env": {Selected: []string{"stage"}}}
	if _, err := a.Forms.AnswerInteraction(a.Bob, m.ID, "approve", values); err != nil {
		t.Errorf("a reader answers: %v", err)
	}
	n := chat.NewInteraction{UI: parsed(t, approval)}
	if _, err := a.Messages.Post(a.Bob, a.General, chat.NewMessage{Interaction: &n}); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a reader's form: %v", err)
	}
}

// A poster taken off the list replaces its buttons and forms no more,
// but still closes them.
func TestAPosterOffTheListClosesButReplacesNoForm(t *testing.T) {
	a := assistants.NewAnswers(t)
	if _, err := a.Channels.UpdateChannel(a.Ada, a.General, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement)}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Channels.SetPosters(a.Ada, a.General, []chat.Poster{{Kind: chat.PosterAccount, ID: a.BobID}}); err != nil {
		t.Fatal(err)
	}
	n := chat.NewInteraction{UI: parsed(t, approval)}
	m, err := a.Messages.Post(a.Bob, a.General, chat.NewMessage{Interaction: &n})
	if err != nil {
		t.Fatal(err)
	}
	ui := parsed(t, approval)
	if _, err := a.Forms.UpdateInteraction(a.Bob, m.ID, chat.InteractionChange{UI: &ui}); err != nil {
		t.Fatalf("a poster replaces it: %v", err)
	}
	if _, err := a.Channels.SetPosters(a.Ada, a.General, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Forms.UpdateInteraction(a.Bob, m.ID, chat.InteractionChange{UI: &ui}); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("off the list, it replaces it: %v", err)
	}
	if _, err := a.Forms.UpdateInteraction(a.Bob, m.ID, chat.InteractionChange{Close: true}); err != nil {
		t.Errorf("off the list, it closes it: %v", err)
	}
}
