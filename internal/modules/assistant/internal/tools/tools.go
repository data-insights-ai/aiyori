// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package tools

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// Tool is a capability the model may call in a run. A built-in tool runs
// as the assistant through the chat service and only in the conversation
// that asked: every target is checked against the job in code, never left
// to the prompt (add-assistant-tool). Names, descriptions and inputs are
// those of the MCP task tools of the same name (the mcp module).
type Tool struct {
	Spec runs.ToolSpec
	// Writes says it changes something; hooks may ask the person first.
	Writes bool
	// Confirm asks the person first whatever the rules say: a question
	// (ask_person), setting a recurring task, a follow-up where others
	// read along. No trust rule lifts it (docs/explanation/trust-rules.md).
	Confirm bool
	// ConfirmAfterResult asks the person first for a call made after any
	// tool result in this answer, unless a trust rule lifts it past the
	// countermeasures: what the model read there (a thread, a connector, a
	// skill, a page) may steer it to send that out (use_browser).
	ConfirmAfterResult bool
	// ConfirmByDefault asks the person first unless a trust rule lifts it
	// (docs/explanation/trust-rules.md): a writing tool in the person's own account, a
	// connector's writing tool.
	ConfirmByDefault bool
	// CountedByAPI says the api counts a call a trust rule lets run as it
	// runs it (a module's tool, moduletools): the run only reads the count.
	CountedByAPI bool
	// Group is the tool group the organization's caps on trust rules name
	// (hooks.Groups); empty for a tool that never asks.
	Group string
	// Needs is the scope the API key that asked for the run must have for
	// the run to offer the tool (ForAsker); empty for none. NeedsRead asks
	// for chat:read besides it: the api reads the conversation as the asker.
	Needs     string
	NeedsRead bool
	// From is the connector it belongs to: a run loads such a tool on
	// demand (find_tools, load_tools), unless Loaded offers it from the
	// first round.
	From   Source
	Loaded bool
	// Those of module.AssistantTool (ForStep); Material is TakesMaterial.
	Inside, Drafts, Material bool
	// Prepare parses a call's input before any hook sees it and names the
	// targets hooks match; it may rewrite the input to its canonical form.
	Prepare func(ctx context.Context, c *runs.ToolCall) (ToolArgs, error)
	Run     func(ctx context.Context, p ToolArgs) (ToolOutput, error)
}

// ToolArgs is a call whose input parsed: what it names, loaded and
// checked, and the targets hooks match, built from the parsed values, so
// no other spelling of an id passes a rule by.
type ToolArgs struct {
	in      toolInput
	message chat.MessageView
	// before bounds the replies read_thread reads (ForVisitor); zero for
	// the newest.
	before uuid.UUID
	Skill  runs.SkillCard
	path   string
	// args, inputs and callID are a script's arguments, its input files
	// and the call that runs it.
	args    []string
	inputs  []uuid.UUID
	outputs []string
	callID  string
	// steps are a browser run's.
	steps []runs.BrowserStep
	// AsksRead says the script's skill reads the run's channel through a
	// key once the person agrees; readConfirmation is the confirmation of
	// this call that records their yes, zero without one.
	AsksRead         bool
	ReadConfirmation uuid.UUID
	// Confirmation is the confirmation that records the person's yes to
	// this call, with Confirmed: the api runs a module tool's call that
	// needs one only on it (moduletools).
	Confirmation uuid.UUID
	// input is a connector tool's input as the model gave it.
	input map[string]any
	// later is the input of a tool that acts later.
	later laterInput
	// text is report_progress's step or ask_person's question; reply is
	// the person's answer to the question, once they gave it.
	Text, Reply string
	// form is the buttons and form of show_form.
	form *chat.NewInteraction
	// poll is create_poll's message, without its conversation.
	poll *chat.NewMessage
	// entries are the proposals of propose_entries; Material is what its
	// run read and was given (also a tool's Inside), which the answer loop sets.
	entries  []memory.NewEntry
	Material []memory.Material
	// Input is the parsed input of a tool a sub-package builds
	// (search_workspace, search_handbook), which only it reads.
	Input any
	// file is a workspace tool's input, web a web tool's, command run's,
	// found find_tools' and load_tools'.
	file    fileCall
	web     webCall
	command commandCall
	found   foundCall
	// proposal is propose_skill's input, parsed.
	proposal runs.SkillProposal
	// Loaded are the tools the run loaded before a load_tools call
	// (Loaded), which the answer loop sets.
	Loaded  []string
	Targets []string
	// Asks asks the person first for this call unless a trust rule lifts
	// it (a page the person did not name, a command with internet);
	// Confirmed says the person said yes to it. Confirm asks for this call
	// whatever the rules say (a skill proposal that tells people outside
	// the conversation, docs/explanation/trust-rules.md).
	Asks, Confirmed, Confirm bool
	// Destinations are where the call sends, Guards the guarded actions it
	// is (module.Guard), which no personal rule lifts (docs/explanation/trust-rules.md).
	Destinations []runs.Destination
	Guards       []string
	// Outbound says this call's input leaves Aiyori where its tool's
	// do not always (a command with internet).
	Outbound bool
	// Opaque and Payload are the call's as runs.HookCall says.
	Opaque, Payload bool
}

// toolInput is what the built-in tools take.
type toolInput struct {
	Message string `json:"message"`
	Emoji   string `json:"emoji,omitempty"`
	Limit   int    `json:"limit,omitempty"`
	Before  string `json:"before,omitempty"`
}

// ToolOutput is a tool's result before it is encoded: the texts the
// response phase redacts and cuts, and how they become the result.
type ToolOutput struct {
	Texts  []string
	Encode func(texts []string) (string, error)
	// Read is what a module's tool read (a Drive file), which the answer
	// names whatever the model wrote.
	Read []module.ToolSource
	// Images go with the result to the model (runs.ToolResult.Images).
	Images []runs.Image
	// Usage is what the tool paid a model for (web_search), added to the
	// run's usage and so to its payer's.
	Usage *runs.Usage
	// References are the deferred tools the result loads
	// (runs.ToolResult.References).
	References []string
	// RunNote is runs.ToolResult.RunNote.
	RunNote string
}

// The tool errors the model reads; nothing of the infrastructure.
var (
	ErrOutside   = errors.New("that message is not in this conversation")
	ErrToolInput = errors.New("the input is not valid for this tool")
)

// ObjectSchema is the JSON schema of a tool's input object. It allows no
// other properties, so a misspelled argument of the model is refused rather than
// silently ignored.
func ObjectSchema(properties map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

// Builtins are an answer's tools on the conversation of j, and
// propose_entries for its channel's record.
func (a *Kit) Builtins(j chat.AnswerJob) map[string]Tool {
	prepare := func(thread bool) func(context.Context, *runs.ToolCall) (ToolArgs, error) {
		return func(ctx context.Context, c *runs.ToolCall) (ToolArgs, error) {
			return a.prepareMessage(ctx, j, thread, c)
		}
	}
	out := map[string]Tool{
		"read_thread": {
			Spec: runs.ToolSpec{
				Name: "read_thread",
				Description: "A thread of this conversation: its first message and its newest replies, oldest first. " +
					"When it has older ones, the result says before which reply to read on.",
				Schema: ObjectSchema(map[string]any{
					"message": map[string]any{"type": "string", "description": "The thread's first message or any reply in it"},
					"limit":   map[string]any{"type": "integer", "minimum": 0, "maximum": 100, "description": "How many replies; 20 when left out"},
					"before":  map[string]any{"type": "string", "description": "Only replies older than this one, by its id; the newest when left out"},
				}, "message"),
			},
			Needs:   identity.ScopeChatRead,
			Prepare: prepare(true),
			Run:     func(ctx context.Context, p ToolArgs) (ToolOutput, error) { return a.readThread(ctx, j, p) },
		},
		"react": {
			Spec: runs.ToolSpec{
				Name:        "react",
				Description: "Add an emoji reaction to a message of this conversation.",
				Schema: ObjectSchema(map[string]any{
					"message": map[string]any{"type": "string", "description": "The message's id"},
					"emoji": map[string]any{
						"type": "string", "minLength": 1, "maxLength": 64,
						"description": "One emoji as its characters, or a custom emoji as :name: (listCustomEmoji)",
					},
				}, "message", "emoji"),
			},
			Writes:  true,
			Needs:   identity.ScopeChatWrite,
			Prepare: prepare(false),
			Run:     func(ctx context.Context, p ToolArgs) (ToolOutput, error) { return a.react(ctx, j, p) },
		},
	}
	maps.Copy(out, a.proposeTools(j))
	if t, ok := a.formTool(j); ok {
		out[showFormTool] = t
	}
	if t, ok := a.pollTool(j); ok {
		out[CreatePollTool] = t
	}
	return out
}

// prepareMessage parses c's input and loads the message it names in j's
// conversation; for a thread, its first message is a target too. It
// rewrites c's input to the canonical id, so what a confirmation shows
// and resumes is what the hooks matched.
func (a *Kit) prepareMessage(ctx context.Context, j chat.AnswerJob, thread bool, c *runs.ToolCall) (ToolArgs, error) {
	raw, err := json.Marshal(c.Input)
	if err != nil {
		return ToolArgs{}, ErrToolInput
	}
	var in toolInput
	if json.Unmarshal(raw, &in) != nil {
		return ToolArgs{}, ErrToolInput
	}
	id, err := uuid.Parse(in.Message)
	if err != nil {
		return ToolArgs{}, ErrToolInput
	}
	in.Message = id.String()
	c.Input["message"] = in.Message
	m, err := a.inConversation(ctx, j, id)
	if err != nil {
		return ToolArgs{}, err
	}
	p := ToolArgs{in: in, message: m, Targets: []string{"messages/" + in.Message}}
	if thread && m.ThreadRootID != (uuid.UUID{}) {
		p.Targets = append(p.Targets, "messages/"+m.ThreadRootID.String())
	}
	return p, nil
}

// inConversation loads a message the assistant reads in the job's
// conversation; any other is ErrOutside.
func (a *Kit) inConversation(ctx context.Context, j chat.AnswerJob, id uuid.UUID) (chat.MessageView, error) {
	m, err := a.Chat.Message(ctx, id)
	if err != nil || m.ChannelID != j.ChannelID || m.Deleted() {
		return chat.MessageView{}, ErrOutside
	}
	return m, nil
}

func (a *Kit) readThread(ctx context.Context, j chat.AnswerJob, p ToolArgs) (ToolOutput, error) {
	root := p.message
	if root.ThreadRootID != (uuid.UUID{}) {
		var err error
		if root, err = a.inConversation(ctx, j, root.ThreadRootID); err != nil {
			return ToolOutput{}, err
		}
	}
	limit := p.in.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	before, err := p.repliesBefore()
	if err != nil {
		return ToolOutput{}, err
	}
	page, err := a.Chat.Replies(ctx, root.ID, before, limit)
	if err != nil {
		return ToolOutput{}, fmt.Errorf("replies: %w", err)
	}
	people, err := a.Roster(ctx, j.ChannelID)
	if err != nil {
		return ToolOutput{}, err
	}
	all := runs.Transcript(runs.WithoutAnswers(append(page.Items, root)), people, j.AssistantID)
	turns := runs.Bounded(all, a.Limits.ContextTokens)
	older := olderReplies(page.Next, len(all), turns)
	texts := make([]string, len(turns))
	for i, t := range turns {
		texts[i] = t.Text
	}
	return ToolOutput{Texts: texts, Encode: func(texts []string) (string, error) {
		for i := range turns {
			turns[i].Text = texts[i]
		}
		out := map[string]any{"thread": turns}
		if older != "" {
			out["olderReplies"] = map[string]string{"before": older}
		}
		// The people it names, by the refs of the conversation.
		if listed, _ := people.Listing(turns, []runs.Message{runs.Part(out)}, a.Limits.ContextTokens/runs.PeopleShare); len(listed) > 0 {
			out["people"] = listed
		}
		b, err := json.Marshal(out)
		return string(b), err
	}}, nil
}

// repliesBefore is the reply before which read_thread reads: the one the
// model names, never past what a visitor may read (ForVisitor).
func (p ToolArgs) repliesBefore() (uuid.UUID, error) {
	bound := cmp.Or(p.before, uuid.Max())
	if p.in.Before == "" {
		return bound, nil
	}
	before, err := uuid.Parse(p.in.Before)
	if err != nil {
		return uuid.UUID{}, ErrToolInput
	}
	if before.Compare(bound) > 0 {
		return bound, nil
	}
	return before, nil
}

// olderReplies is the reply before which the thread goes on, "" when
// shown, of all the messages read, begins with its first reply: the
// oldest shown when some were cut to fit the context, else the page's
// next.
func olderReplies(next uuid.UUID, all int, shown []runs.Line) string {
	switch {
	case len(shown) < all:
		return shown[0].ID
	case next != (uuid.UUID{}):
		return next.String()
	}
	return ""
}

func (a *Kit) react(ctx context.Context, j chat.AnswerJob, p ToolArgs) (ToolOutput, error) {
	if err := a.notHeld(ctx, j.ReplyID); err != nil {
		return ToolOutput{}, err
	}
	if err := a.Chat.React(ctx, p.message.ID, p.in.Emoji); err != nil {
		if errors.Is(err, chat.ErrInvalidInput) {
			return ToolOutput{}, ErrToolInput
		}
		return ToolOutput{}, fmt.Errorf("react: %w", err)
	}
	return Plain("Reacted with " + p.in.Emoji + "."), nil
}

// Plain is a result of one text.
func Plain(text string) ToolOutput {
	return ToolOutput{Texts: []string{text}, Encode: func(texts []string) (string, error) { return texts[0], nil }}
}

// ToolError is what the model reads of a tool's error: its own words
// for the errors it caused, nothing of the infrastructure.
func ToolError(err error) string {
	switch {
	case errors.Is(err, ErrOutside):
		return "That message is not in this conversation."
	case errors.Is(err, ErrToolInput):
		return "The input is not valid for this tool."
	case errors.Is(err, errNoSkill):
		return "There is no such skill or file."
	case errors.Is(err, sandbox.ErrInputs):
		return "Those files cannot go to the script: they must be ready files of this conversation, at most 10 and 25 MiB together."
	case errors.Is(err, runs.ErrBrowserSteps):
		return "The steps are not valid: 1 to 20 steps, at most 3 screenshots, navigate to http or https URLs only, and each action with what it needs."
	case errors.Is(err, errTooLarge):
		return "This needs more CPU or memory than the sandboxes of this server have."
	case errors.Is(err, runs.ErrConnector):
		return "The connector's service did not answer; try again later or answer without it."
	case errors.As(err, new(refusal)):
		return err.Error()
	default:
		return ResultFailed
	}
}

// ResultFailed is what the model reads of a call that failed.
const ResultFailed = "The call failed."
