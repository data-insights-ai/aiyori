// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// SlashCommandsChanged is the realtime event, on chat.PublicChannels,
// that a source's slash commands may have changed: every composer
// refetches its menu. A source emits it after the change is stored.
const SlashCommandsChanged = "commands.changed"

// SlashSource says where a slash command comes from.
type SlashSource string

// The sources, in the order the composer's menu lists them.
const (
	SlashBuiltin     SlashSource = "builtin"
	SlashIntegration SlashSource = "integration"
	SlashAgent       SlashSource = "agent"
	// SlashWorkflow is a channel's workflow whose trigger is a command.
	SlashWorkflow SlashSource = "workflow"
)

// SlashBuiltins are the commands every Aiyori has, which the integrations
// module answers and lists first. No integration or workflow takes their
// names. Their descriptions are English; the web app shows them in the
// person's language by name. /remind is listed, so no other source takes
// its name and the menu offers it, but the composer runs it itself
// through createReminder: a reminder is the reminders module's.
var SlashBuiltins = []SlashCommand{
	{Name: "me", Description: "Say what you are doing, in italics.", ArgumentHint: "<action>", Source: SlashBuiltin},
	{Name: "poll", Description: "Start a poll.", ArgumentHint: polls.CommandUsage, Source: SlashBuiltin},
	{Name: "remind", Description: "Set a reminder for yourself.", ArgumentHint: "me <what> at 15:30 | in 20 min | tomorrow", Source: SlashBuiltin},
	{Name: "shrug", Description: `Add ¯\_(ツ)_/¯ to a message.`, ArgumentHint: "[message]", Source: SlashBuiltin},
	{Name: "topic", Description: "Set the channel's topic.", ArgumentHint: "<text>", Source: SlashBuiltin},
}

// IsSlashBuiltin reports whether name is one of SlashBuiltins.
func IsSlashBuiltin(name string) bool {
	return slices.ContainsFunc(SlashBuiltins, func(c SlashCommand) bool { return c.Name == name })
}

// SlashVisibility is who sees a command's answer: the channel, or only
// the caller.
type SlashVisibility string

// The visibilities.
const (
	SlashPublic  SlashVisibility = "public"
	SlashPrivate SlashVisibility = "private"
)

// SlashCommand is one entry of the composer's menu.
type SlashCommand struct {
	Name         string
	Description  string
	ArgumentHint string
	Source       SlashSource
}

// SlashRun is a command as the caller typed it. ThreadRootID, when set, is
// checked to be a thread of the command's channel.
type SlashRun struct {
	Name         string
	Arguments    string
	ThreadRootID uuid.UUID
}

// SlashResult is what a command did: posted a message (public), or
// answered only the caller (private): with Markdown that is not stored,
// or, for an assistant's command, an answer that streams (AnswerID).
type SlashResult struct {
	Visibility SlashVisibility
	MessageID  uuid.UUID
	Markdown   string
	// AssistantID is the assistant that answers an assistant's command.
	AssistantID uuid.UUID
	// AnswerID names an assistant's answer, which streams to the caller
	// after the response; zero when it gave none (Problem).
	AnswerID uuid.UUID
	// Problem says why that assistant did not answer, or that its answer
	// was cut off: one of chat's answer problems, or "empty" when there
	// was nothing to read.
	Problem string
	// WorkflowRunID is the run a workflow's command started.
	WorkflowRunID uuid.UUID
}

// SlashContext is where a command runs: the caller and the channel as
// the caller sees it, already checked to be one they are a member of.
type SlashContext struct {
	Caller  identity.Principal
	Channel chat.ChannelView
}

// SlashCommands is one module's source of slash commands
// (Provides.SlashCommands): the integrations module asks every module's
// after its own built-in and registered ones (Core.SlashCommands).
// Commands lists only what the caller may run in the channel; Run
// answers ok false for a name the source does not have. Names are every
// name the source may list, whoever asks where: another source's command
// may not take one, as the menu would run only the first source's (a
// workflow's command is refused at save, an integration's at
// registration).
type SlashCommands interface {
	Commands(ctx context.Context, at SlashContext) ([]SlashCommand, error)
	Run(ctx context.Context, at SlashContext, run SlashRun) (SlashResult, bool, error)
	Names(ctx context.Context) ([]string, error)
}
