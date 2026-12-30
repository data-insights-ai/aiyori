// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package commands

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/reading"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/tools"
)

// The personal slash commands (docs/explanation/assistants.md#who-pays). Their descriptions are English;
// the web app shows them in the person's language by name.
var commandList = []module.SlashCommand{
	{Name: "catchup", Description: "Catch up on what you have not read here, privately.", Source: module.SlashAgent},
	{Name: "summarize", Description: "Summarize a period here, privately.", ArgumentHint: "<today|12h|7d>", Source: module.SlashAgent},
	{
		Name:         "ask",
		Description:  "Ask about the last 30 days here and the rest of the workspace, privately.",
		ArgumentHint: "<question>", Source: module.SlashAgent,
	},
	{Name: "decisions", Description: "Propose the decisions, open questions and action items here for the channel's record.", Source: module.SlashAgent},
}

// problemEmpty: the channel or thread held nothing to read, so no model
// was called; /ask asks the rest of the workspace then.
const problemEmpty = "empty"

// problemOff: the channel's assistant mode is off, which keeps it away
// from AI providers entirely; nothing was read or called.
const problemOff = "off"

// Reader is what a command reads of chat, as the caller: the messages of
// a channel or thread through the permission-checked lists, and their
// text through Bodies, which refuses an encrypted conversation (ADR 0006).
type Reader interface {
	Channel(ctx context.Context, id uuid.UUID) (chat.ChannelView, error)
	Members(ctx context.Context, channelID uuid.UUID) ([]chat.Member, error)
	Message(ctx context.Context, id uuid.UUID) (chat.MessageView, error)
	// InChannel refuses a thread that is not one of the channel.
	InChannel(ctx context.Context, channelID, root uuid.UUID) error
	Messages(ctx context.Context, channelID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	Replies(ctx context.Context, rootID, before uuid.UUID, limit int) (chat.Page[chat.MessageView], error)
	Bodies(ctx context.Context, channelID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error)
}

// commandBase is what both halves of a command read: the assistants, the
// caller's view of chat and the directory, within the limits.
type commandBase struct {
	store    assistant.Store
	accounts assistant.Accounts
	models   assistant.Models
	chat     Reader
	people   runs.Directory
	limits   runs.Limits
	now      func() time.Time
}

// Commands answers the personal slash commands `/catchup`, `/summarize`
// `/ask` and `/decisions` as an module.SlashCommands, in serve: with the
// caller's permissions, paid by the personal side, and privately. It
// checks what it can at once, records the run and hands it to the work
// role (CommandWorker), which calls the model; the response names the
// answer, which streams to the caller.
type Commands struct {
	commandBase
	runs    runs.Runs
	billing runs.Checker
	answers assistant.CommandAnswers
	queue   CommandQueue
	modules tools.ModuleTools
	log     *slog.Logger
}

// CommandPorts are the ports Commands work on.
type CommandPorts struct {
	Store    assistant.Store
	Runs     runs.Runs
	Accounts assistant.Accounts
	Models   assistant.Models
	Billing  runs.Checker
	Chat     Reader
	People   runs.Directory
	// Answers keep each answer from its start; Queue hands its run on.
	Answers assistant.CommandAnswers
	Queue   CommandQueue
	// ModuleTools are the modules' own tools, which a revision's context
	// other than the conversation needs; nil offers none.
	ModuleTools tools.ModuleTools
	// Log takes an answer that could not be deleted; nil discards it.
	Log *slog.Logger
	// Now is the clock, time.Now when nil; tests set it.
	Now func() time.Time
}

// NewCommands returns the commands on their ports within limits.
func NewCommands(p CommandPorts, limits runs.Limits) *Commands {
	return &Commands{
		commandBase: newCommandBase(p.Store, p.Accounts, p.Models, p.Chat, p.People, limits, p.Now),
		runs:        p.Runs, billing: p.Billing, answers: p.Answers, queue: p.Queue, modules: p.ModuleTools, log: assistant.LogOr(p.Log),
	}
}

func newCommandBase(
	store assistant.Store, accounts assistant.Accounts, models assistant.Models, reader Reader,
	people runs.Directory, limits runs.Limits, now func() time.Time,
) commandBase {
	if now == nil {
		now = time.Now
	}
	return commandBase{store: store, accounts: accounts, models: models, chat: reader, people: people, limits: limits, now: now}
}

// Commands implements module.SlashCommands: the commands are there
// for a person whom an assistant answers, outside encrypted conversations
// and channels whose assistant mode is off.
func (c *Commands) Commands(ctx context.Context, at module.SlashContext) ([]module.SlashCommand, error) {
	if at.Channel.Encrypted || at.Channel.AssistantMode == chat.AssistantOff {
		return nil, nil
	}
	if _, ok, err := c.answering(ctx, at.Caller.UserID); err != nil || !ok {
		return nil, err
	}
	return slices.Clone(commandList), nil
}

// Names implements module.SlashCommands: every command, whoever an
// assistant answers.
func (c *Commands) Names(context.Context) ([]string, error) {
	out := make([]string, len(commandList))
	for i, cmd := range commandList {
		out[i] = cmd.Name
	}
	return out, nil
}

// Run implements module.SlashCommands.
func (c *Commands) Run(ctx context.Context, at module.SlashContext, run module.SlashRun) (module.SlashResult, bool, error) {
	if !slices.ContainsFunc(commandList, func(i module.SlashCommand) bool { return i.Name == run.Name }) || at.Channel.Encrypted {
		return module.SlashResult{}, false, nil
	}
	who, ok, err := c.answering(ctx, at.Caller.UserID)
	if err != nil || !ok {
		return module.SlashResult{}, false, err
	}
	if at.Channel.AssistantMode == chat.AssistantOff {
		return module.SlashResult{Visibility: module.SlashPrivate, AssistantID: who.ID, Problem: problemOff}, true, nil
	}
	people, err := c.people.Directory(ctx)
	if err != nil {
		return module.SlashResult{}, true, fmt.Errorf("directory: %w", err)
	}
	sc, err := scopeOf(run, at.Channel, c.now(), zoneOf(people, at.Caller.UserID))
	if err != nil {
		return module.SlashResult{}, true, err
	}
	sc.caller = at.Caller.UserID
	result := module.SlashResult{Visibility: module.SlashPrivate, AssistantID: who.ID}
	result.AnswerID, result.Problem, err = c.begin(ctx, who, sc, people, assistant.CommandRequest{
		Name: run.Name, Arguments: run.Arguments, ThreadRootID: run.ThreadRootID, KeyID: at.Caller.KeyID, At: sc.at,
	})
	return result, true, err
}

// answering is the assistant that answers person's commands: their own
// enabled one (the one they marked, else the oldest), else the
// organization's enabled default. Only people have commands.
func (c *Commands) answering(ctx context.Context, person uuid.UUID) (identity.User, bool, error) {
	u, err := c.usable(ctx, person)
	if err != nil || len(u.own) == 0 && u.organization == nil {
		return identity.User{}, false, err
	}
	if len(u.own) > 0 {
		if i := slices.IndexFunc(u.own, func(a identity.User) bool { return u.settings[a.ID].Default }); i >= 0 {
			return u.own[i], true, nil
		}
		return u.own[0], true, nil
	}
	return *u.organization, true, nil
}

// usableBy is what a person may have answer them privately: their own
// enabled assistants, oldest first, and the organization's enabled ones,
// with the organization's default.
type usableBy struct {
	own, shared  []identity.User
	organization *identity.User
	settings     map[uuid.UUID]assistant.Settings
}

// usable lists the assistants that may answer person privately; none for
// an account that is no person.
func (c *Commands) usable(ctx context.Context, person uuid.UUID) (usableBy, error) {
	kinds, err := c.accounts.Kinds(ctx, []uuid.UUID{person})
	if err != nil || kinds[person] != identity.KindPerson {
		return usableBy{}, err
	}
	accounts, err := c.accounts.AssistantAccounts(ctx)
	if err != nil {
		return usableBy{}, err
	}
	u := usableBy{}
	if u.settings, err = c.store.AllSettings(ctx); err != nil {
		return usableBy{}, err
	}
	for _, a := range accounts {
		set, ok := u.settings[a.ID]
		switch {
		case !ok || a.Disabled:
		case a.OwnerID != nil && *a.OwnerID == person:
			u.own = append(u.own, a)
		case a.OwnerID == nil:
			u.shared = append(u.shared, a)
			if set.Default {
				u.organization = &a
			}
		}
	}
	slices.SortFunc(u.own, func(x, y identity.User) int { return cmp.Or(x.CreatedAt.Compare(y.CreatedAt), x.ID.Compare(y.ID)) })
	return u, nil
}

// prepared is a command's model call and the key that pays it; in the
// work role also its tools (read_skill) and the chain of rules they pass.
type prepared struct {
	call   runs.Call
	charge runs.Charge
	chain  runs.Chain
	tools  map[string]tools.Tool
	// version is the settings' version the call is made with.
	version int
	// limit is which connectors the assistant may use.
	limit assistant.ConnectorLimit
	// leftOut says a translation read less than it was asked: older
	// messages, or the end of a long one, did not fit (problemLeftOut).
	leftOut bool
	// caller is who ran the command, as the work role reads for them.
	caller identity.Principal
	// people names the conversation's people, whom the answer's refs
	// mean (runs.Roster.Mentions).
	people runs.Roster
	// show is the text as its caller gets it, when not people's mentions
	// (shown): a revision keeps its draft's (revised).
	show func(string) string
	// asking is the command's arguments, the caller's own words in it.
	asking string
	// read are the messages the command read, by id: propose_entries
	// hands them to the record, which reads again who wrote each
	// (answering.Rounds.Read).
	read []memory.Material
}

// charging resolves the key that pays a call: Checker's in serve,
// Billing's, with its secret, in the work role.
type charging func(ctx context.Context, b runs.Bill) (runs.Charge, chat.AnswerProblem, error)

// prepare reads what the command covers as the caller in ctx, builds its
// model call and has charge resolve the personal side's key and check its
// limits, or says why there is no call; nothing is paid for then.
func (c *commandBase) prepare(ctx context.Context, who identity.User, sc scope, directory []identity.Person, charge charging) (prepared, string) {
	settings, err := c.store.Settings(ctx, who.ID)
	if err != nil {
		return prepared{}, string(chat.ProblemFailed)
	}
	org, err := c.store.OrganizationInstructions(ctx)
	if err != nil {
		return prepared{}, string(chat.ProblemFailed)
	}
	messages, more, err := c.read(ctx, sc)
	switch {
	case chat.Unreadable(err), errors.Is(err, chat.ErrEncrypted):
		return prepared{}, string(chat.ProblemNoAccess)
	case err != nil:
		return prepared{}, string(chat.ProblemFailed)
	case len(messages) == 0 && sc.needsMessages():
		return prepared{}, problemEmpty
	}
	limit := reading.Budget(c.models.Catalog(), c.limits, settings.Provider, settings.Model)
	sc.remember = sc.remember.Within(limit)
	limit -= sc.remember.Tokens()
	// Without the members the command stops: whether a guest is among them
	// (docs/explanation/guests.md) bounds whom it names.
	members, err := c.chat.Members(ctx, sc.channel)
	if err != nil {
		return prepared{}, string(chat.ProblemFailed)
	}
	people := runs.RosterOf(directory, sc.channel).WithMembers(members)
	call, cut := callOf(who.DisplayName, people, settings, org, sc, messages, limit)
	model, _ := c.models.Catalog().Model(settings.Provider, settings.Model)
	paid, problem, err := charge(ctx, runs.Bill{
		Trigger: runs.TriggerCommand, ChannelID: sc.channel, Direct: sc.direct, PersonID: sc.caller,
		Provider: settings.Provider, Priced: model.Priced, At: sc.at,
	})
	switch {
	case err != nil:
		return prepared{}, string(chat.ProblemFailed)
	case problem != "":
		return prepared{}, string(problem)
	}
	call.MaxTokens, call.Provider, call.Secret = c.limits.MaxOutputTokens, settings.Provider, paid.Secret
	leftOut := sc.command == assistant.TranslateCommand && (more || cut)
	out := prepared{call: call, charge: paid, version: settings.Version, limit: settings.Connectors, people: people, leftOut: leftOut}
	for _, m := range messages {
		out.read = append(out.read, memory.Material{Origin: memory.Origin{Kind: memory.OriginMessage, ID: m.ID.String()}})
	}
	if sc.command == assistant.DraftCommand {
		out.show = revised(sc.draft.Text, people)
	}
	return out, ""
}

// needsMessages says whether a command without messages to read has
// nothing to do (problemEmpty): /ask also searches the rest of the
// workspace (search_workspace), and a revision has its draft.
func (sc scope) needsMessages() bool {
	return sc.command != "ask" && sc.command != assistant.DraftCommand
}

// callOf builds the command's model call from what it read, within limit
// tokens, with org, the organization's instructions, where the owner's
// go too (a translation and a revision carry neither); cut says what it read was cut.
func callOf(name string, people runs.Roster, s assistant.Settings, org string, sc scope, read []chat.MessageView, limit int) (runs.Call, bool) {
	switch sc.command {
	case assistant.TranslateCommand:
		return translationCall(s, sc.language, people, read, limit)
	case assistant.DraftCommand:
		return draftCall(s, people, sc, read, limit)
	}
	return commandCall(name, people, s, org, sc, read, limit)
}
