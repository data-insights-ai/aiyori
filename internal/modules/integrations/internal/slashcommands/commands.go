// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package slashcommands

import (
	"context"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
)

// Commands lists the slash commands the caller may use in a channel they
// are a member of: every source's, a name only once (the first source's).
func (s *Service) Commands(ctx context.Context, channelID uuid.UUID) ([]module.SlashCommand, error) {
	at, err := s.commandContext(ctx, channelID)
	if err != nil {
		return nil, err
	}
	var out []module.SlashCommand
	for _, src := range s.sources() {
		list, err := src.Commands(ctx, at)
		if err != nil {
			return nil, err
		}
		for _, c := range list {
			if !slices.ContainsFunc(out, func(o module.SlashCommand) bool { return o.Name == c.Name }) {
				out = append(out, c)
			}
		}
	}
	return out, nil
}

// RunCommand runs a slash command in a channel the caller is a member of.
func (s *Service) RunCommand(ctx context.Context, channelID uuid.UUID, run module.SlashRun) (module.SlashResult, error) {
	at, err := s.commandContext(ctx, channelID)
	if err != nil {
		return module.SlashResult{}, err
	}
	run.Name = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(run.Name), "/"))
	run.Arguments = strings.TrimSpace(run.Arguments)
	for _, src := range s.sources() {
		result, ok, err := src.Run(ctx, at, run)
		if ok || err != nil {
			return result, err
		}
	}
	return module.SlashResult{}, integrations.Invalid("name", "no such command here")
}

func (s *Service) commandContext(ctx context.Context, channelID uuid.UUID) (module.SlashContext, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return module.SlashContext{}, err
	}
	c, err := s.Chat.Channel(ctx, channelID)
	if err != nil {
		return module.SlashContext{}, err
	}
	if c.Role == "" {
		return module.SlashContext{}, integrations.ErrForbidden
	}
	return module.SlashContext{Caller: p, Channel: c}, nil
}

// builtins are the commands every Aiyori has. Their descriptions are
// English; the web app shows them in the person's language by name.
// /remind is listed, so no integration takes its name and the menu offers
// it, but the composer runs it itself through CreateReminder: a reminder
// is the reminders module's, which integrations does not call.
type builtins struct{ s *Service }

var builtinList = []module.SlashCommand{
	{Name: "me", Description: "Say what you are doing, in italics.", ArgumentHint: "<action>", Source: module.SlashBuiltin},
	{Name: "remind", Description: "Set a reminder for yourself.", ArgumentHint: "me <what> at 15:30 | in 20 min | tomorrow", Source: module.SlashBuiltin},
	{Name: "shrug", Description: `Add ¯\_(ツ)_/¯ to a message.`, ArgumentHint: "[message]", Source: module.SlashBuiltin},
	{Name: "topic", Description: "Set the channel's topic.", ArgumentHint: "<text>", Source: module.SlashBuiltin},
}

func isBuiltin(name string) bool {
	return slices.ContainsFunc(builtinList, func(c module.SlashCommand) bool { return c.Name == name })
}

// Commands implements CommandSource: /me and /shrug post text, so not in
// an encrypted or archived channel; /topic only for those who manage it;
// /remind posts nothing, so everywhere.
func (b builtins) Commands(ctx context.Context, at module.SlashContext) ([]module.SlashCommand, error) {
	var out []module.SlashCommand
	for _, c := range builtinList {
		if b.allowed(at, c.Name) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (builtins) allowed(at module.SlashContext, name string) bool {
	c := at.Channel
	if name == "remind" {
		return true
	}
	if c.Archived() {
		return false
	}
	if name == "topic" {
		return c.Kind != chat.KindDirect && (c.Role == chat.RoleOwner || at.Caller.ActsAsAdmin())
	}
	return !c.Encrypted
}

// Run implements CommandSource.
func (b builtins) Run(ctx context.Context, at module.SlashContext, run module.SlashRun) (module.SlashResult, bool, error) {
	if !isBuiltin(run.Name) {
		return module.SlashResult{}, false, nil
	}
	if !b.allowed(at, run.Name) {
		return module.SlashResult{}, true, integrations.ErrForbidden
	}
	if run.Name == "remind" {
		return module.SlashResult{}, true, integrations.Invalid("name", "/remind is set through CreateReminder (POST /api/v1/reminders)")
	}
	if run.Name == "topic" {
		_, err := b.s.Chat.UpdateChannel(ctx, at.Channel.ID, channels.ChannelChange{Topic: &run.Arguments})
		return module.SlashResult{Visibility: module.SlashPublic}, true, err
	}
	text := strings.TrimSpace(run.Arguments + ` ¯\\\_(ツ)\_/¯`)
	if run.Name == "me" {
		if run.Arguments == "" {
			return module.SlashResult{}, true, integrations.Invalid("arguments", "/me needs an action")
		}
		text = "_" + run.Arguments + "_"
	}
	m, err := b.s.Chat.Post(ctx, at.Channel.ID, chat.NewMessage{Markdown: text, ThreadRootID: run.ThreadRootID})
	return module.SlashResult{Visibility: module.SlashPublic, MessageID: m.ID}, true, err
}

// sources are the slash commands in the order the menu asks them: the
// built-in, the registered, then the other modules'.
func (s *Service) sources() []module.SlashCommands {
	return append([]module.SlashCommands{builtins{s}, registered{s}}, s.Others()...)
}
