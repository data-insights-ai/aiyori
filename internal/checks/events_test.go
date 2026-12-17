// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"os"
	"slices"
	"testing"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/checks"
)

// The web app's list of the server's events is the tree's: a new event
// reaches the everyEvent test, which wants a handler for it.
func TestTheWebAppKnowsEveryRealtimeEvent(t *testing.T) {
	root, err := os.OpenRoot("../..")
	if err != nil {
		t.Fatal(err)
	}
	events, err := checks.ServerEvents(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []string{"message.posted", "commands.changed", "assistant-tasks.changed", "group_links.changed"} {
		if !slices.Contains(events, e) {
			t.Errorf("%s is missing from %v", e, events)
		}
	}
	got, err := root.ReadFile("web/src/realtime/serverEvents.gen.ts")
	if err != nil || string(got) != checks.EventsTS(events) {
		t.Errorf("web/src/realtime/serverEvents.gen.ts is out of date (%v): run make generate", err)
	}
}

// A module hears only the chat events listed in chat.Emitted (BuildAll
// refuses others), so an event chat writes to the outbox and leaves out
// there is one no module can ever follow.
func TestEveryEventChatWritesIsListed(t *testing.T) {
	root, err := os.OpenRoot("../..")
	if err != nil {
		t.Fatal(err)
	}
	events, err := checks.EventsUnder(root, "internal/chat/")
	if err != nil {
		t.Fatal(err)
	}
	// These go out at once or by the relay, never through the outbox.
	direct := []chat.EventType{chat.TypingStarted, chat.ChannelAdvanced, chat.ThreadAdvanced}
	for _, e := range events {
		if _, ok := chat.Emitted[chat.EventType(e)]; !ok && !slices.Contains(direct, chat.EventType(e)) {
			t.Errorf("chat writes %s, which chat.Emitted does not list", e)
		}
	}
}
