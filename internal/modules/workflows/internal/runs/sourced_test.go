// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/auth/oauth2/v2"
	xoauth2 "golang.org/x/oauth2"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors"
	"github.com/data-insights-ai/aiyori/internal/modules/connectors/connectorstest"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets/datasetstest"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/runs"
)

// desk is a built-in connector with one reading tool, which answers how
// many tickets are open, and the people it was called for.
type desk struct {
	id    uuid.UUID
	calls []uuid.UUID
}

func (d *desk) Entry() module.BuiltinEntry {
	return module.BuiltinEntry{ID: d.id, Name: "desk", Title: "Desk", Accesses: []string{"tickets"}}
}

func (d *desk) App(context.Context, string, []string, string, module.BuiltinClient) (module.BuiltinApp, error) {
	return module.BuiltinApp{}, nil
}

func (d *desk) Granted(string) []string { return []string{"tickets"} }

func (d *desk) Account(*xoauth2.Token, string) (module.BuiltinAccount, error) {
	return module.BuiltinAccount{}, nil
}

func (d *desk) Tools() []module.BuiltinTool {
	return []module.BuiltinTool{{Name: "desk_open", Group: "desk", Schema: map[string]any{"type": "object"}, Access: "tickets"}}
}

func (d *desk) Groups() []module.ToolGroup { return nil }

func (d *desk) Call(_ context.Context, at module.AssistantToolContext, _ string, _ jsontext.Value) (module.ToolResult, error) {
	d.calls = append(d.calls, at.PersonID)
	return module.ToolResult{Text: `{"open":12}`}, nil
}

// setChat is the world's chat as the data sets ask it.
type setChat struct{ *fakeChat }

func (c setChat) DocumentsChannel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	return c.Channel(ctx, id)
}

func (setChat) InGroups(context.Context, uuid.UUID, []uuid.UUID) (bool, error) { return false, nil }

// setFillers are the world's workflows as the data sets ask for them,
// and its legal holds.
type setFillers struct{ *world }

func (f setFillers) OwnerOf(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	wf, err := f.store.Workflow(ctx, id)
	return wf.OwnerID, err
}

func (setFillers) NameOf(context.Context, uuid.UUID) (string, error) { return "", nil }

func (setFillers) Waits(context.Context, uuid.UUID) (bool, error) { return false, nil }

func (setFillers) WriteDecided(context.Context, uuid.UUID) error { return nil }

func (f setFillers) HeldScope(context.Context) (records.HeldScope, error) { return f.held, nil }

// sourced is a world whose connector and dataset steps use the connectors'
// and the data sets' own services.
type sourced struct {
	*world
	desk        *desk
	connections *connectors.Service
	stored      *connectorstest.Connectors
	sets        *datasets.Service
	set         uuid.UUID
	flow        workflows.Workflow
}

// newSourced has the member create a data set for the owner and
// themselves, which the owner's own workflow fills from the owner's
// connection. The other one reads the channel, not the data set. The
// connector step acts in a channel the owner keeps when they leave the data
// set's, so there only the data set refuses them.
func newSourced(t *testing.T) *sourced {
	t.Helper()
	w := newWorld(t)
	w.chat.members[w.channel][w.other] = chat.RoleMember
	s := &sourced{world: w, desk: &desk{id: uuid.NewV7()}, stored: connectorstest.NewConnectors()}
	// Every look at the clock is later, as in a run.
	now := func() time.Time {
		w.now = w.now.Add(time.Second)
		return w.now
	}
	s.connections = connectors.NewService(connectors.Ports{
		Store: s.stored, States: oauth2.NewMemoryStateStore(), Audit: w.audit, Now: now, Logger: slog.New(slog.DiscardHandler),
		Sealer: connectorstest.Sealer{}, BuiltinTokens: connectorstest.Sealer{}, Secrets: connectorstest.Sealer{},
		Builtins: func() []module.Builtin { return []module.Builtin{s.desk} },
	})
	s.connections.PutEntries(t.Context())
	if _, err := s.stored.PutInstallationApp(t.Context(), connectors.InstallationApp{ServerID: s.desk.id, ClientID: "client"}, connectors.Event{}); err != nil {
		t.Fatal(err)
	}
	s.sets = datasets.NewService(datasetstest.NewStore(), setChat{w.chat}, w.accounts, w.audit, datasets.WithClock(now), datasets.WithHolds(setFillers{w}))
	s.sets.UseWorkflows(setFillers{w})
	w.defs = workflows.NewService(workflows.Ports{
		Store: w.store, Chat: w.chat, Accounts: w.accounts, Audit: w.audit, Now: now,
		Integrations: w.integrations, Connectors: s.connections, DataSets: s.sets,
		Held: func(context.Context) (records.HeldScope, error) { return w.held, nil },
	})
	w.runs = engineOn(runs.Ports{
		Store: w.store, Definitions: w.defs, Chat: w.chat, Accounts: w.accounts, Audit: w.audit, Reminders: w.reminders, Record: w.record,
		Now: now, Calls: w.integrations, Connectors: s.connections, Trust: w.tools, DataSets: s.sets,
	})
	d, err := s.sets.Create(w.as(w.member), w.channel, datasets.New{
		Name: "Open tickets", Columns: []datasets.Column{{Name: "open", Type: datasets.TypeNumber}},
		Audience: datasets.AudienceChosen, People: []uuid.UUID{w.owner, w.member},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.set = d.ID
	s.connect()
	s.flow = w.own(`{"trigger":{"kind":"webhook"},"steps":[
	  {"id":"read","kind":"connector","connectorId":"` + s.desk.id.String() + `","tool":"desk_open","place":"` + w.second.String() + `"},
	  {"id":"fill","kind":"dataset","dataSet":"` + s.set.String() + `","cells":{"open":"{{steps.read.answer.open}}"}}]}`)
	return s
}

// connect gives the owner a connection.
func (s *sourced) connect() uuid.UUID {
	s.t.Helper()
	id, err := s.stored.SaveConnection(s.t.Context(), connectors.Connection{
		ID: uuid.NewV7(), ServerID: s.desk.id, Side: connectors.SidePerson, OwnerID: s.owner, Account: "owner@example.org",
		Accesses: []string{"tickets"}, ConnectedBy: s.owner,
	}, connectors.Event{})
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

// filled runs the workflow and checks how the run ended and what the
// member then finds: how many rows, and why the last update failed.
func (s *sourced) filled(when string, state workflows.RunState, rows int, failure datasets.Reason) datasets.View {
	s.t.Helper()
	s.received(s.flow, `{}`)
	list, _, err := s.runs.List(s.as(s.owner), s.flow.ID, uuid.UUID{}, 1)
	if err != nil || len(list) != 1 || list[0].State != state {
		s.t.Errorf("%s: run %+v, %v; want it %s", when, list, err, state)
	}
	d, err := s.sets.Get(s.as(s.member), s.set)
	if err != nil || d.Rows != rows || d.Failure.Reason != failure {
		s.t.Errorf("%s: %d rows, failure %q, %v; want %d, %q", when, d.Rows, d.Failure.Reason, err, rows, failure)
	}
	return d
}

func (s *sourced) wantOwnersRows(reader uuid.UUID, n int) {
	s.t.Helper()
	page, err := s.sets.Rows(s.as(reader), s.set, uuid.UUID{}, 10)
	if err != nil || len(page.Items) != n || slices.ContainsFunc(page.Items, func(r datasets.Row) bool {
		return r.By != s.owner || r.WorkflowID != s.flow.ID || r.Cells["open"] != 12.0
	}) {
		s.t.Errorf("rows %+v, %v; want %d of the owner's", page.Items, err, n)
	}
}

// What a workflow reads with its owner's connection stays the owner's in
// the data set, which names them: only its readers see it, and showing it
// to more takes it away and stops the workflow until the owner agrees.
func TestRowsReadWithAConnectionKeepItsOwner(t *testing.T) {
	s := newSourced(t)
	d := s.filled("connected", workflows.RunSucceeded, 1, "")
	if len(d.Fillers) != 1 || d.Fillers[0].AgreedBy != s.owner || !slices.Equal(s.desk.calls, []uuid.UUID{s.owner}) {
		t.Errorf("filled by %+v, read for %v; want the owner %v", d.Fillers, s.desk.calls, s.owner)
	}
	s.wantOwnersRows(s.member, 1)
	if _, err := s.sets.Rows(s.as(s.other), s.set, uuid.UUID{}, 10); !errors.Is(err, datasets.ErrForbidden) {
		t.Errorf("who is not chosen read the rows: %v", err)
	}
	everyone := datasets.AudienceChannel
	d, err := s.sets.Update(s.as(s.member), s.set, datasets.Change{Version: d.Version, Audience: &everyone})
	if err != nil || d.Rows != 0 || d.Fillers[0].AgreedBy != (uuid.UUID{}) {
		t.Fatalf("shown to more: %d rows, filled by %+v, %v", d.Rows, d.Fillers, err)
	}
	s.filled("detached", workflows.RunFailed, 0, datasets.ReasonDetached)
	if _, err := s.sets.Reattach(s.as(s.owner), s.set, s.flow.ID, d.Version); err != nil {
		t.Fatal(err)
	}
	s.filled("agreed", workflows.RunSucceeded, 1, "")
	s.wantOwnersRows(s.other, 1)
}

// An owner who disconnects or leaves the channel writes nothing more: the
// data set keeps what it has and says why.
func TestAnOwnerWhoIsGoneFillsNothing(t *testing.T) {
	s := newSourced(t)
	s.filled("connected", workflows.RunSucceeded, 1, "")
	own, err := s.connections.Connections(s.as(s.owner), connectors.ConnectionFilter{Side: connectors.SidePerson})
	if err != nil || len(own) != 1 {
		t.Fatalf("connections %+v, %v", own, err)
	}
	if err := s.connections.Disconnect(s.as(s.owner), own[0].ID); err != nil {
		t.Fatal(err)
	}
	s.filled("disconnected", workflows.RunFailed, 1, datasets.ReasonFailed)
	s.connect()
	s.filled("connected again", workflows.RunSucceeded, 2, "")
	s.chat.leave(s.channel, s.owner)
	s.filled("left", workflows.RunFailed, 2, datasets.ReasonNotAllowed)
	s.wantOwnersRows(s.member, 2)
	if _, err := s.sets.Rows(s.as(s.owner), s.set, uuid.UUID{}, 10); !errors.Is(err, datasets.ErrNotFound) {
		t.Errorf("who left the channel read the rows: %v", err)
	}
}
