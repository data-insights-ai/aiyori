// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package connections_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/meetingstest"
)

// world is the part on fakes: Google set up as the fake tool and the
// connectors module's connections in memory.
type world struct {
	s    *connections.Service
	kept *meetingstest.Connections
	now  time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	tool := meetingstest.NewMeetingTool()
	w := &world{kept: meetingstest.NewConnections(), now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	core := meetings.NewService(meetings.Ports{
		Store: meetingstest.NewStore(), Connections: w.kept,
		Providers: map[meetings.Tool]meetings.Provider{meetings.ToolGoogle: tool},
		Now:       func() time.Time { return w.now },
	})
	w.s = connections.NewService(core)
	return w
}

// A person acts with the account they name, their first otherwise, and
// is told which accounts they may name; without one they connect.
func TestThePersonActsWithTheAccountTheyName(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ada := uuid.NewV7()
	if _, err := w.s.ActorOf(t.Context(), ada, meetings.ToolGoogle, ""); !meetings.IsNotConnected(err) {
		t.Errorf("without a connection: %v", err)
	}
	w.kept.Connect(meetings.Connection{UserID: ada, Tool: meetings.ToolGoogle, Account: "ada@example.org"}, "access-1")
	second := w.kept.Connect(meetings.Connection{
		UserID: ada, Tool: meetings.ToolGoogle, Account: "ada@example.net",
	}, "access-2")
	if a, err := w.s.ActorOf(t.Context(), ada, meetings.ToolGoogle, ""); err != nil || a.Account != "ada@example.org" || a.Access != "access-1" {
		t.Errorf("first: %+v %v", a, err)
	}
	if a, err := w.s.ActorOf(t.Context(), ada, meetings.ToolGoogle, " ADA@Example.NET"); err != nil || a.Account != "ada@example.net" {
		t.Errorf("an account named in mixed case: %+v %v", a, err)
	}
	if a, err := w.s.ActorOf(t.Context(), ada, meetings.ToolGoogle, "ADA@example.net"); err != nil || a.Account != "ada@example.net" || a.Access != "access-2" {
		t.Errorf("named: %+v %v", a, err)
	}
	if _, err := w.s.Connection(t.Context(), ada, meetings.ToolGoogle, "ada@example.com"); !errors.Is(err, meetings.ErrInvalidInput) {
		t.Errorf("an account not connected: %v", err)
	}
	w.kept.Refuse(second)
	if _, err := w.s.ActorOf(t.Context(), ada, meetings.ToolGoogle, "ada@example.net"); !meetings.IsNotConnected(err) {
		t.Errorf("a refused grant: %v", err)
	}
	if _, err := w.s.ActorOf(t.Context(), ada, meetings.ToolGoogle, "bob@example.org"); !meetings.IsNotConnected(err) {
		t.Errorf("an account no longer connected: %v", err)
	}
}
