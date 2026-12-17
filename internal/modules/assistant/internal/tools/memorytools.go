// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// Memory is what a run remembers and proposes through the memory module;
// *memory.Service is one. Propose and Remembered act as the caller in the
// context; NotesFor checks none.
type Memory interface {
	Propose(ctx context.Context, in memory.Proposal) ([]memory.Entry, error)
	Remembered(ctx context.Context, channelID uuid.UUID) ([]memory.Entry, error)
	NotesFor(ctx context.Context, assistantID, ownerID uuid.UUID) ([]memory.Note, error)
}

// ProposeTool proposes entries for the channel's record. Where the channel
// acts, an entry counts at once for the person who asked, as far as they
// may post there and it carries no foreign input; an observer's run acts
// for nobody, so its entries wait for a person and it may call it too.
const ProposeTool = "propose_entries"

// proposeSpec is the tool's name, description and input. The MCP task tool
// of the same name (the mcp module) also takes the channel and names an
// owner by name or id: its caller reads no people refs.
var proposeSpec = runs.ToolSpec{
	Name: ProposeTool,
	Description: "Propose decisions, open questions and action items of this conversation for the channel's record, each linked to " +
		"the message it comes from. Where the channel acts, an entry counts at once unless a link or mention in it comes only from " +
		"a tool result, a file or what no member wrote; every other entry waits until people in the channel confirm, edit or reject it. " +
		"Give an action item's owner, or the person a question is asked, by their ref from \"people\", and an action item's due date, " +
		"when the conversation says them; leave the owner out when the conversation does not make clear which person it is.",
	Schema: ObjectSchema(map[string]any{
		"entries": map[string]any{"type": "array", "minItems": 1, "maxItems": memory.MaxPerProposal, "items": ObjectSchema(map[string]any{
			"kind":    map[string]any{"type": "string", "enum": []string{"decision", "question", "actionItem"}},
			"text":    map[string]any{"type": "string", "minLength": 1, "maxLength": 500, "description": "The entry in one sentence"},
			"message": map[string]any{"type": "string", "description": "The id of the message it comes from"},
			"owner": map[string]any{
				"type": "string",
				"description": "Who does an action item, or whom a question is asked: their ref from \"people\" (or id); " +
					"a plain name only when exactly one person has it",
			},
			"due": map[string]any{"type": "string", "format": "date-time", "description": "An action item's due date, RFC 3339 with offset"},
		}, "kind", "text", "message")},
	}, "entries"),
}

// proposeInput is what propose_entries takes.
type proposeInput struct {
	Entries []proposedEntry `json:"entries"`
}

// proposedEntry is one entry of propose_entries.
type proposedEntry struct {
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Message string `json:"message"`
	Owner   string `json:"owner,omitempty"`
	Due     string `json:"due,omitempty"`
}

// proposeTools is the tool of a run that proposes entries from j's
// conversation, as the caller of propose's context: the assistant in an
// answer, the person in a command, with assistant naming who proposes then.
func (a *Kit) proposeTools(j chat.AnswerJob) map[string]Tool {
	if a.Memory == nil {
		return nil
	}
	var asked uuid.UUID
	if !j.Asked.Unasked() {
		asked = j.RequestedBy
	}
	return map[string]Tool{ProposeTool: Proposing(a.Memory, a.People, a.Chat, ProposingFor{ChannelID: j.ChannelID, Asked: asked, RunID: j.ReplyID},
		func(ctx context.Context, id uuid.UUID) (chat.MessageView, error) { return a.inConversation(ctx, j, id) })}
}

// ChannelMembers lists a conversation's members.
type ChannelMembers interface {
	Members(ctx context.Context, channelID uuid.UUID) ([]chat.Member, error)
}

// ProposingFor is where and for whom propose_entries proposes: the
// channel, the person who asked, the assistant a command proposes as, and
// the answer whose run proposes (memory.Proposal).
type ProposingFor struct {
	ChannelID, Asked, Assistant, RunID uuid.UUID
}

// Proposing is the propose_entries tool on f's channel: in names a message
// of the conversation, people and members resolve an owner's name.
func Proposing(m Memory, people runs.Directory, members ChannelMembers, f ProposingFor,
	in func(ctx context.Context, id uuid.UUID) (chat.MessageView, error),
) Tool {
	channelID := f.ChannelID
	return Tool{
		Spec:  proposeSpec,
		Needs: identity.ScopeMemoryWrite,
		Prepare: func(ctx context.Context, c *runs.ToolCall) (ToolArgs, error) {
			entries, targets, err := parseProposal(ctx, rosterOf(people, members, channelID), channelID, c, in)
			return ToolArgs{entries: entries, Targets: targets}, err
		},
		Run: func(ctx context.Context, p ToolArgs) (ToolOutput, error) {
			entries, err := m.Propose(ctx, memory.Proposal{
				ChannelID: channelID, Assistant: f.Assistant, For: f.Asked, RunID: f.RunID, Material: p.Material, Entries: p.entries,
			})
			if err != nil {
				return ToolOutput{}, memoryError(err)
			}
			acting := 0
			for _, e := range entries {
				if e.InEffect() {
					acting++
				}
			}
			return Plain(fmt.Sprintf("%d entries count now; %d wait until people in the channel confirm or reject them.", acting, len(entries)-acting)), nil
		},
	}
}

// ResultsRead is what the tool calls of turns returned, as material no
// person wrote, which propose_entries hands the record (memory.Material):
// each a tool's result, or a file where a module's tool read one. Neither
// is named: the record shows the channel's readers where foreign input
// came from, and a tool or file of the asker's is none of theirs.
func ResultsRead(turns []runs.Turn) []memory.Material {
	var out []memory.Material
	for _, t := range turns {
		for _, res := range t.Results {
			origin := memory.Origin{Kind: memory.OriginToolResult}
			if len(res.Read) > 0 {
				origin.Kind = memory.OriginFile
			}
			out = append(out, memory.Material{Origin: origin, Text: res.Content})
		}
	}
	return out
}

// rosterOf reads, once a call needs it, the directory as the conversation
// of channelID names it, with its members: beside a guest (ADR 0019) the
// members alone, so an owner is never someone the guest does not see.
func rosterOf(people runs.Directory, members ChannelMembers, channelID uuid.UUID) func(context.Context) (runs.Roster, error) {
	return func(ctx context.Context) (runs.Roster, error) {
		directory, err := people.Directory(ctx)
		if err != nil {
			return runs.Roster{}, fmt.Errorf("directory: %w", err)
		}
		in, err := members.Members(ctx, channelID)
		if err != nil {
			return runs.Roster{}, fmt.Errorf("members: %w", err)
		}
		return runs.RosterOf(directory, channelID).WithMembers(in), nil
	}
}

// parseProposal reads c's input: each message in the conversation, an
// owner by ref, id or a name only one person has (ownerNamed), a due date
// in RFC 3339; the channel and the messages are targets the hooks match.
func parseProposal(ctx context.Context, roster func(context.Context) (runs.Roster, error), channelID uuid.UUID, c *runs.ToolCall,
	in func(context.Context, uuid.UUID) (chat.MessageView, error),
) ([]memory.NewEntry, []string, error) {
	targets := []string{"channels/" + channelID.String()}
	raw, err := json.Marshal(c.Input)
	if err != nil {
		return nil, nil, ErrToolInput
	}
	var p proposeInput
	if json.Unmarshal(raw, &p) != nil || len(p.Entries) == 0 || len(p.Entries) > memory.MaxPerProposal {
		return nil, nil, ErrToolInput
	}
	var named *runs.Roster
	owner := func(raw string) (uuid.UUID, error) {
		if named == nil {
			r, err := roster(ctx)
			if err != nil {
				return uuid.UUID{}, err
			}
			named = &r
		}
		return ownerNamed(*named, raw)
	}
	out := make([]memory.NewEntry, len(p.Entries))
	for i, e := range p.Entries {
		if out[i], err = parseEntry(ctx, e, in, owner); err != nil {
			return nil, nil, err
		}
		targets = append(targets, "messages/"+out[i].MessageID.String())
	}
	return out, targets, nil
}

// parseEntry reads one entry: its message in the conversation, its due
// date, and its owner by name through owner.
func parseEntry(ctx context.Context, e proposedEntry, in func(context.Context, uuid.UUID) (chat.MessageView, error),
	owner func(string) (uuid.UUID, error),
) (memory.NewEntry, error) {
	id, err := uuid.Parse(e.Message)
	if err != nil {
		return memory.NewEntry{}, ErrToolInput
	}
	m, err := in(ctx, id)
	if err != nil {
		return memory.NewEntry{}, err
	}
	out := memory.NewEntry{Kind: memory.Kind(e.Kind), Text: e.Text, MessageID: m.ID}
	if e.Due != "" {
		if out.DueAt, err = time.Parse(time.RFC3339, e.Due); err != nil {
			return memory.NewEntry{}, ErrToolInput
		}
	}
	if e.Owner != "" {
		if out.OwnerID, err = owner(e.Owner); err != nil {
			return memory.NewEntry{}, err
		}
	}
	return out, nil
}

// ownerNamed is the one person people names by raw: their ref in the
// conversation, their id or, when only one person has it, their exact
// display name. An assistant, a service account, an account outside the
// directory and anything else are refused, so a guess assigns nobody.
func ownerNamed(people runs.Roster, raw string) (uuid.UUID, error) {
	if id, ok := people.Account(raw); ok {
		_, known := people.People[id]
		switch {
		case !known:
			return uuid.UUID{}, errNoOwner
		case !people.IsPerson(id):
			return uuid.UUID{}, refusal{"An action item's owner is a person of this workspace, never an assistant; leave the owner out and a person sets it."}
		}
		return id, nil
	}
	var found uuid.UUID
	for id, p := range people.People {
		if people.IsPerson(id) && strings.EqualFold(p.DisplayName, strings.TrimSpace(raw)) {
			if found != (uuid.UUID{}) {
				return uuid.UUID{}, ambiguous(people)
			}
			found = p.ID
		}
	}
	if found == (uuid.UUID{}) {
		return uuid.UUID{}, errNoOwner
	}
	return found, nil
}

// errNoOwner is the answer for an owner the roster does not hold: an
// unknown ref or name, or an account outside it, alike.
var errNoOwner = refusal{"Nobody has that ref or exact name; leave the owner out and a person sets it."}

// ambiguous is the answer for a name several people have; beside a guest
// (ADR 0019) it is errNoOwner, so the answers tell the guest nothing about
// who exists.
func ambiguous(people runs.Roster) error {
	if people.Guests() {
		return errNoOwner
	}
	return refusal{"Several people have that name; give the owner's ref from \"people\", or leave the owner out and a person sets it."}
}

// memoryError is what the model reads of a refusal: the memory module's
// own words for a field or a bound; chat's refusals as access.
func memoryError(err error) error {
	switch {
	case errors.Is(err, memory.ErrInvalidInput), errors.Is(err, memory.ErrConflict), errors.Is(err, memory.ErrForbidden):
		return refusal{err.Error()}
	case errors.Is(err, chat.ErrNotFound), errors.Is(err, chat.ErrForbidden), errors.Is(err, chat.ErrEncrypted):
		return refusal{"Not possible here: no access, or a channel that keeps no record."}
	}
	return err
}
