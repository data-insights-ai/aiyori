// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package slashcommands

import (
	"context"
	"errors"
	"slices"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/chat/polls"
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

// RunCommand runs a slash command in a channel the caller is a member of,
// in a thread only of that channel: the sources take the thread as checked.
func (s *Service) RunCommand(ctx context.Context, channelID uuid.UUID, run module.SlashRun) (module.SlashResult, error) {
	at, err := s.commandContext(ctx, channelID)
	if err != nil {
		return module.SlashResult{}, err
	}
	if err := s.inThread(ctx, channelID, run.ThreadRootID); err != nil {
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

// inThread refuses a thread that is not one of the channel; none is fine.
// One whose first message was deleted may still be read, as by an
// assistant's summary: a command that posts asks chat (CanPost).
func (s *Service) inThread(ctx context.Context, channelID, root uuid.UUID) error {
	if root == (uuid.UUID{}) {
		return nil
	}
	m, err := s.Chat.Message(ctx, root)
	if err != nil && !errors.Is(err, chat.ErrNotFound) {
		return err
	}
	if err != nil || m.ChannelID != channelID || m.Reply() {
		return chat.ErrNoThread
	}
	return nil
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

// builtins answers the commands every Aiyori has (module.SlashBuiltins).
type builtins struct{ s *Service }

// Commands implements CommandSource: /me, /poll and /shrug post, so not in
// an encrypted or archived channel; /topic only for those who manage it,
// /poll only for those who may create polls; /remind posts nothing, so
// everywhere.
func (b builtins) Commands(ctx context.Context, at module.SlashContext) ([]module.SlashCommand, error) {
	var out []module.SlashCommand
	for _, c := range module.SlashBuiltins {
		ok, err := b.allowed(ctx, at, c.Name)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, c)
		}
	}
	return out, nil
}

func (b builtins) allowed(ctx context.Context, at module.SlashContext, name string) (bool, error) {
	c := at.Channel
	switch {
	case name == "remind":
		return true, nil
	case c.Archived():
		return false, nil
	case name == "topic":
		return c.Kind != chat.KindDirect && (c.Role == chat.RoleOwner || at.Caller.ActsAsAdmin()), nil
	case c.Encrypted:
		return false, nil
	case name == "poll":
		return b.s.Polls.MayCreate(ctx)
	}
	return true, nil
}

// Names implements module.SlashCommands.
func (builtins) Names(context.Context) ([]string, error) {
	out := make([]string, len(module.SlashBuiltins))
	for i, c := range module.SlashBuiltins {
		out[i] = c.Name
	}
	return out, nil
}

// Run implements CommandSource.
func (b builtins) Run(ctx context.Context, at module.SlashContext, run module.SlashRun) (module.SlashResult, bool, error) {
	if !module.IsSlashBuiltin(run.Name) {
		return module.SlashResult{}, false, nil
	}
	ok, err := b.allowed(ctx, at, run.Name)
	if err != nil {
		return module.SlashResult{}, true, err
	}
	if !ok {
		return module.SlashResult{}, true, integrations.ErrForbidden
	}
	if run.Name == "remind" {
		return module.SlashResult{}, true, integrations.Invalid("name", "/remind is set through CreateReminder (POST /api/v1/reminders)")
	}
	if run.Name == "topic" {
		_, err := b.s.Chat.UpdateChannel(ctx, at.Channel.ID, channels.ChannelChange{Topic: &run.Arguments})
		return module.SlashResult{Visibility: module.SlashPublic}, true, err
	}
	if run.Name == "poll" {
		return b.poll(ctx, at, run)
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

// poll posts /poll's poll as the caller, with chat's defaults (docs/explanation/documents-and-polls.md).
// Arguments chat refuses, among them more options than the workspace's
// most, answer with the usage and chat's reason; the web app shows its
// own usage in the person's language.
func (b builtins) poll(ctx context.Context, at module.SlashContext, run module.SlashRun) (module.SlashResult, bool, error) {
	in, err := polls.Command(run.Arguments)
	if err == nil {
		in.ThreadRootID = run.ThreadRootID
		var m chat.MessageView
		m, err = b.s.Chat.Post(ctx, at.Channel.ID, in)
		if err == nil {
			return module.SlashResult{Visibility: module.SlashPublic, MessageID: m.ID}, true, nil
		}
	}
	if errors.Is(err, polls.ErrUsage) {
		return module.SlashResult{}, true, integrations.Invalid("arguments", polls.ErrUsage.Error())
	}
	if errors.Is(err, chat.ErrInvalidInput) {
		return module.SlashResult{}, true, integrations.Invalid("arguments", polls.ErrUsage.Error()+" ("+err.Error()+")")
	}
	return module.SlashResult{}, true, err
}

// sources are the slash commands in the order the menu asks them: the
// built-in, the registered, then the other modules'. The module provides
// its registered ones too (Registered), for the workflows' names; among
// the others they would come too late, so they are left out there.
func (s *Service) sources() []module.SlashCommands {
	others := slices.DeleteFunc(slices.Clone(s.Others()), func(src module.SlashCommands) bool {
		_, own := src.(registered)
		return own
	})
	return append([]module.SlashCommands{builtins{s}, registered{s}}, others...)
}

// Registered are the commands admins registered for integrations, as the
// module's slash commands (module.Provides.SlashCommands): so another
// module learns their names.
func (s *Service) Registered() module.SlashCommands { return registered{s} }
