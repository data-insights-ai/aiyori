// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package checks_test

import (
	"os"
	"slices"
	"testing"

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
