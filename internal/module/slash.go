// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package module

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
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
	SlashAssistant   SlashSource = "assistant"
)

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

// SlashRun is a command as the caller typed it.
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
// answers ok false for a name the source does not have.
type SlashCommands interface {
	Commands(ctx context.Context, at SlashContext) ([]SlashCommand, error)
	Run(ctx context.Context, at SlashContext, run SlashRun) (SlashResult, bool, error)
}
