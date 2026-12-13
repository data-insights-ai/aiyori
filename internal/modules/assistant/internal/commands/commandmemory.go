// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package commands runs a person's own slash commands: Commands offers them
// to the integrations module as a command source, and CommandWorker
// answers them in the work role, with translations and draft revisions.
// It builds on answering, so a command's run is bounded and audited as an
// answer is.
package commands

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/reading"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// remembered is what a command's run remembers, read as its caller: the
// channel's confirmed entries, and with withNotes the owner's notes when
// the caller owns the assistant (/decisions reads none: what it proposes
// is the channel's, not the owner's). Neither failing stops the command.
func (w *CommandWorker) remembered(caller context.Context, who identity.User, r runs.Run, withNotes bool) reading.Remembrance {
	if w.memory == nil {
		return reading.Remembrance{}
	}
	people, _ := w.people.Directory(caller)
	entries, _ := w.memory.Remembered(caller, r.ChannelID)
	var notes []memory.Note
	if withNotes && who.OwnerID != nil && *who.OwnerID == r.RequestedBy {
		notes, _ = w.memory.NotesFor(caller, r.AssistantID, r.RequestedBy)
	}
	return reading.Remembrance{Record: reading.Record(entries, runs.RosterOf(people, r.ChannelID)), Notes: reading.NoteTexts(notes)}
}

// proposing is /decisions' propose_entries: it reads and proposes as the
// caller, who ran it, in the name of the assistant that answers them.
func (w *CommandWorker) proposing(principal identity.Principal, r runs.Run) tools.Tool {
	in := func(ctx context.Context, id uuid.UUID) (chat.MessageView, error) {
		m, err := w.chat.Message(ctx, id)
		if err != nil || m.ChannelID != r.ChannelID || m.Deleted() {
			return chat.MessageView{}, tools.ErrOutside
		}
		return m, nil
	}
	t := tools.Proposing(w.memory, w.people, w.chat, tools.ProposingFor{ChannelID: r.ChannelID, Asked: r.RequestedBy, Assistant: r.AssistantID}, in)
	prepare, run := t.Prepare, t.Run
	t.Prepare = func(ctx context.Context, c *runs.ToolCall) (tools.ToolArgs, error) {
		return prepare(identity.WithPrincipal(ctx, principal), c)
	}
	t.Run = func(ctx context.Context, p tools.ToolArgs) (tools.ToolOutput, error) {
		return run(identity.WithPrincipal(ctx, principal), p)
	}
	return t
}
