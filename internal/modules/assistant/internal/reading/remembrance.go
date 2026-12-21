// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package reading

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// Remembrance is what a run remembers: the channel's confirmed, open
// entries, newest first, and the person's notes for the assistant. It is
// one user part before the conversation (Material.Parts): it changes only when
// someone confirms or edits an entry or a note, so the conversation's
// first cache breakpoint keeps it in the cached prefix.
type Remembrance struct {
	Record []recordItem `json:"record,omitzero"`
	Notes  []string     `json:"notes,omitzero"`
	// othersRecord says an entry of Record is not the asker's alone:
	// someone else asked for, proposed or confirmed it (Material.Foreign).
	othersRecord bool
}

// rememberShare is the part of a call's budget the remembrance may take
// at most; the conversation gets the rest.
const rememberShare = 4

// Parts is r as the user part that leads the call; none when empty.
func (r Remembrance) Parts() []runs.Message {
	if len(r.Record) == 0 && len(r.Notes) == 0 {
		return nil
	}
	return []runs.Message{runs.Part(r)}
}

// Tokens is what r costs in the model's context.
func (r Remembrance) Tokens() int {
	if p := r.Parts(); len(p) > 0 {
		return runs.Estimated(p[0].Text)
	}
	return 0
}

// Within is r cut to a share of budget: the oldest entries go first, then
// the newest notes.
func (r Remembrance) Within(budget int) Remembrance {
	limit := budget / rememberShare
	for r.Tokens() > limit && len(r.Record) > 0 {
		r.Record = r.Record[:len(r.Record)-1]
	}
	for r.Tokens() > limit && len(r.Notes) > 0 {
		r.Notes = r.Notes[:len(r.Notes)-1]
	}
	return r
}

// remembered is what a run of j remembers within budget: the channel's
// confirmed entries as the assistant reads them, and its owner's notes in
// the owner's own run; nothing for a key without memory:read, as for a
// command. Neither failing stops the answer: it goes on without them.
func (rd *Reader) remembered(ctx context.Context, j chat.AnswerJob, people runs.Roster, budget int) Remembrance {
	if rd.Memory == nil || runs.AskerDoing(ctx, rd.Callers, j, identity.ScopeMemoryRead) != nil {
		return Remembrance{}
	}
	entries, _ := rd.Memory.Remembered(ctx, j.ChannelID)
	var notes []memory.Note
	if runs.HookScopeOf(j).PersonID != (uuid.UUID{}) {
		notes, _ = rd.Memory.NotesFor(ctx, j.AssistantID, j.RequestedBy)
	}
	r := Remembrance{Record: Record(entries, people), Notes: NoteTexts(notes)}.Within(budget)
	r.othersRecord = slices.ContainsFunc(entries[:len(r.Record)], func(e memory.Entry) bool {
		return e.ConfirmedBy != j.RequestedBy || cmp.Or(e.RequestedBy, e.ProposedBy) != j.RequestedBy
	})
	return r
}

// recordItem is an entry in effect as the model reads it: Confirmed says
// whether a person confirmed it, and By names what wrote an entry in
// effect unconfirmed (an assistant, a workflow, a closed poll), so the
// model never takes automation's entry for the people's word (docs/explanation/documents-and-polls.md,
// "Autonomy").
type recordItem struct {
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	Message   string `json:"message,omitzero"`
	Owner     string `json:"owner,omitzero"`
	Due       string `json:"due,omitzero"`
	By        string `json:"by,omitzero"`
	Confirmed bool   `json:"confirmed"`
}

// Record is entries as the model reads them, each owner by its ref.
func Record(entries []memory.Entry, people runs.Roster) []recordItem {
	out := make([]recordItem, len(entries))
	for i, e := range entries {
		out[i] = recordItem{Kind: string(e.Kind), Text: e.Text, Confirmed: e.State == memory.StateConfirmed}
		if !out[i].Confirmed && e.By.Kind != "" && e.By.Kind != memory.ByPerson {
			out[i].By = string(e.By.Kind)
		}
		if e.OwnerID != (uuid.UUID{}) {
			out[i].Owner = people.Ref(e.OwnerID)
		}
		if e.MessageID != (uuid.UUID{}) {
			out[i].Message = e.MessageID.String()
		}
		if !e.DueAt.IsZero() {
			out[i].Due = e.DueAt.UTC().Format(time.RFC3339)
		}
	}
	return out
}

// NoteTexts are the texts of notes as the model reads them.
func NoteTexts(notes []memory.Note) []string {
	out := make([]string, len(notes))
	for i, n := range notes {
		out[i] = n.Text
	}
	return out
}
