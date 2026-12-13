// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package slashcommands_test

import (
	"errors"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/egress"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations/integrationstest"
)

// A built-in command posts as its caller, so a reader of an announcement
// channel posts nothing through it.
func TestABuiltinCommandFollowsThePostingMode(t *testing.T) {
	h := integrationstest.NewHarness(t)
	alice, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	if _, err := h.Parts.AddMember(alice, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Parts.UpdateChannel(alice, c.ID, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Commands.RunCommand(bob, c.ID, module.SlashRun{Name: "shrug", Arguments: "no idea"}); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a reader's /shrug: %v", err)
	}
	if _, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "shrug", Arguments: "no idea"}); err != nil {
		t.Errorf("the owner's: %v", err)
	}
}

// A registered command calls an outside service for its caller: a reader
// of an announcement channel calls none, and nothing is logged; a poster
// still runs it.
func TestACustomCommandCallsNothingForAReader(t *testing.T) {
	h := integrationstest.NewHarness(t)
	called := 0
	h.Sender.Answer = func(egress.Request) (egress.Response, error) {
		called++
		return egress.Response{Status: 200, Body: []byte(`{"text":"Deployed"}`)}, nil
	}
	admin, _ := h.Admin()
	command(h, admin, "deploy", module.SlashPrivate)
	alice, _ := h.Member()
	bob, bobID := h.Member()
	c := h.Channel(alice, "ops", chat.KindPublic)
	if _, err := h.Parts.AddMember(alice, c.ID, bobID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Parts.UpdateChannel(alice, c.ID, channels.ChannelChange{PostingMode: new(chat.PostingAnnouncement), ReaderReplies: new(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Commands.RunCommand(bob, c.ID, module.SlashRun{Name: "deploy"}); !errors.Is(err, chat.ErrNotPoster) {
		t.Errorf("a reader's /deploy: %v", err)
	}
	if called != 0 || len(h.Store.AllDeliveries()) != 0 {
		t.Errorf("called %d times, logged %+v", called, h.Store.AllDeliveries())
	}
	if _, err := h.Commands.RunCommand(alice, c.ID, module.SlashRun{Name: "deploy"}); err != nil || called != 1 {
		t.Errorf("the owner's: %v, called %d", err, called)
	}
}
