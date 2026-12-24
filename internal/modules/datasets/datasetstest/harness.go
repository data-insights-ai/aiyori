// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package datasetstest

import (
	"context"
	"encoding/json/jsontext"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/messages"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/datasets"
)

// Harness is the datasets service on the real chat service and in-memory
// stores.
type Harness struct {
	*chattest.Stack
	Store   *Store
	Service *datasets.Service
	// Agents are the accounts that are no people, Groups who is in a group.
	Agents map[uuid.UUID]bool
	Groups chattest.Groups
	// Scope is what the legal holds in force keep.
	Scope records.HeldScope
	// Connections are the readers' tools.
	Connections *Connections
	// Owners are the workflows' owners, Woken the steps told that a person
	// decided.
	Owners map[uuid.UUID]uuid.UUID
	Woken  []uuid.UUID
	// Names are the workflows' names by who may read the workflow and the
	// workflow.
	Names map[[2]uuid.UUID]string
	// Unlocked are the workflows whose owner was read outside a
	// transaction, where it may change at once.
	Unlocked []uuid.UUID
	// Ended are the steps, by effect id, whose runs ended.
	Ended map[uuid.UUID]bool
	// ChannelReads counts the channels the service read for a caller.
	ChannelReads int
}

type (
	core  = chat.Service
	posts = messages.Service
	// chats is the core with the part that knows who may post.
	chats struct {
		*core
		*posts
		h *Harness
	}
)

// DocumentsChannel implements datasets.Chat.
func (c chats) DocumentsChannel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error) {
	c.h.ChannelReads++
	return c.core.DocumentsChannel(ctx, id)
}

// Kinds implements datasets.Accounts.
func (h *Harness) Kinds(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
	out := map[uuid.UUID]identity.Kind{}
	for _, id := range ids {
		out[id] = identity.KindPerson
		if h.Agents[id] {
			out[id] = identity.KindAssistant
		}
	}
	return out, nil
}

// OwnerOf implements datasets.Workflows.
func (h *Harness) OwnerOf(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	if h.Store.inTx(ctx) != nil {
		h.Unlocked = append(h.Unlocked, id)
	}
	return h.Owners[id], nil
}

// NameOf implements datasets.Workflows.
func (h *Harness) NameOf(ctx context.Context, id uuid.UUID) (string, error) {
	p, err := identity.PrincipalFrom(ctx)
	return h.Names[[2]uuid.UUID{p.UserID, id}], err
}

// Waits implements datasets.Workflows.
func (h *Harness) Waits(_ context.Context, effect uuid.UUID) (bool, error) {
	return !h.Ended[effect], nil
}

// WriteDecided implements datasets.Workflows.
func (h *Harness) WriteDecided(_ context.Context, effect uuid.UUID) error {
	h.Woken = append(h.Woken, effect)
	return nil
}

// HeldScope implements datasets.Holds.
func (h *Harness) HeldScope(context.Context) (records.HeldScope, error) { return h.Scope, nil }

// NewHarness builds the harness with opts after its own.
func NewHarness(t *testing.T, opts ...datasets.Option) *Harness {
	h := &Harness{
		Stack: chattest.NewStack(t), Store: NewStore(), Agents: map[uuid.UUID]bool{}, Groups: chattest.Groups{},
		Owners: map[uuid.UUID]uuid.UUID{}, Ended: map[uuid.UUID]bool{},
		Connections: &Connections{Connected: map[uuid.UUID]bool{}, Answer: map[uuid.UUID]string{}},
	}
	h.Stack.Service.SetGroups(h.Groups)
	h.Service = datasets.NewService(h.Store, chats{h.Stack.Service, h.Messages, h}, h, h.Audit, append([]datasets.Option{
		datasets.WithClock(func() time.Time { return h.Now }), datasets.WithHolds(h), datasets.WithSources(h.Connections, nil),
	}, opts...)...)
	h.Service.UseWorkflows(h)
	return h
}

// Joined adds the account to the channel as ctx.
func (h *Harness) Joined(ctx context.Context, channelID, person uuid.UUID) {
	h.T.Helper()
	if _, err := h.Channels.AddMember(ctx, channelID, person); err != nil {
		h.T.Fatalf("add member: %v", err)
	}
}

// Tickets is a data set of open tickets by day, read by who t says.
func Tickets(t datasets.Settings) datasets.New {
	return datasets.New{
		Name: "Open tickets", Settings: t,
		Columns: []datasets.Column{{Name: "day", Type: datasets.TypeTime}, {Name: "open", Type: datasets.TypeNumber}, {Name: "note", Type: datasets.TypeText}},
	}
}

// Keyed is Tickets with a row for each queue.
func Keyed() datasets.New {
	in := Tickets(datasets.Settings{})
	in.Columns = append(in.Columns, datasets.Column{Name: "queue", Type: datasets.TypeText})
	in.Key = "queue"
	return in
}

// DataSet creates a data set as ctx.
func (h *Harness) DataSet(ctx context.Context, channelID uuid.UUID, in datasets.New) datasets.View {
	h.T.Helper()
	d, err := h.Service.Create(ctx, channelID, in)
	if err != nil {
		h.T.Fatalf("create %s: %v", in.Name, err)
	}
	return d
}

// Write writes a row as ctx.
func (h *Harness) Write(ctx context.Context, id uuid.UUID, cells map[string]any) {
	h.T.Helper()
	if _, err := h.Service.Write(ctx, id, []map[string]any{cells}); err != nil {
		h.T.Fatalf("write: %v", err)
	}
}

// Rows are the data set's cells as ctx reads them, the last written first.
func (h *Harness) Rows(ctx context.Context, id uuid.UUID) []datasets.Cells {
	h.T.Helper()
	page, err := h.Service.Rows(ctx, id, uuid.UUID{}, 100)
	if err != nil {
		h.T.Fatalf("rows: %v", err)
	}
	out := make([]datasets.Cells, len(page.Items))
	for i, r := range page.Items {
		out[i] = r.Cells
	}
	return out
}

// Connections are a module.AssistantTools with one reading tool,
// calendar_events, for the people Connected, and one that writes.
type Connections struct {
	Connected map[uuid.UUID]bool
	Answer    map[uuid.UUID]string
	// Calls are the people the tool was called for, with its input.
	Calls []Call
}

// Call is a call of a tool.
type Call struct {
	Person uuid.UUID
	Input  string
}

// CalendarTool is the reading tool of Connections.
const CalendarTool = "calendar_events"

// Tools implements module.AssistantTools.
func (c *Connections) Tools(_ context.Context, at module.AssistantToolContext) (module.ToolOffer, error) {
	if !c.Connected[at.PersonID] {
		return module.ToolOffer{Missing: []module.MissingTools{{Group: module.ToolGroupCalendar, Reason: module.MissingNotConnected}}}, nil
	}
	return module.ToolOffer{Tools: []module.AssistantTool{
		{Name: CalendarTool, Group: module.ToolGroupCalendar}, {Name: "calendar_create", Group: module.ToolGroupCalendar, Writes: true},
	}}, nil
}

// Call implements module.AssistantTools.
func (c *Connections) Call(_ context.Context, at module.AssistantToolContext, name string, input jsontext.Value) (module.ToolResult, error) {
	if name != CalendarTool {
		return module.ToolResult{}, module.ErrUnknownTool
	}
	c.Calls = append(c.Calls, Call{at.PersonID, string(input)})
	return module.ToolResult{Text: c.Answer[at.PersonID]}, nil
}
