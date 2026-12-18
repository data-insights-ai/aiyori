// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package calls

import (
	"context"
	"net/url"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
)

// command is /meet, a built-in of the composer's menu while a call
// provider is set up. Its description is English; the web app shows it
// in the person's language by name and runs it itself through
// createMeetingCall, with its own answer when the person must connect
// first.
var command = module.SlashCommand{Name: "meet", Description: "Start a video call and post its link.", ArgumentHint: "[title]", Source: module.SlashBuiltin}

// Commands is the module's slash commands (module.Provides.SlashCommands).
type Commands struct{ s *Service }

// NewCommands lists /meet through s.
func NewCommands(s *Service) Commands { return Commands{s} }

// Commands implements module.SlashCommands: /meet posts a card, so not
// in an encrypted, archived or deactivated conversation, only to a caller
// whose key may create calls, and only while a call provider is set up.
func (c Commands) Commands(ctx context.Context, at module.SlashContext) ([]module.SlashCommand, error) {
	if !allowed(at) {
		return nil, nil
	}
	tools, err := c.s.CallTools(ctx)
	if err != nil || len(tools) == 0 {
		return nil, err
	}
	return []module.SlashCommand{command}, nil
}

// Names implements module.SlashCommands: /meet, also while no call
// provider is set up, as an admin may set one up.
func (Commands) Names(context.Context) ([]string, error) { return []string{command.Name}, nil }

// Run implements module.SlashCommands: it creates the call as
// createMeetingCall does. Not connected yet, it answers its author alone
// with the link that connects and then creates the call.
func (c Commands) Run(ctx context.Context, at module.SlashContext, run module.SlashRun) (module.SlashResult, bool, error) {
	if run.Name != command.Name {
		return module.SlashResult{}, false, nil
	}
	if !allowed(at) {
		return module.SlashResult{}, true, meetings.ErrForbidden
	}
	ctx = identity.WithPrincipal(ctx, at.Caller)
	in := CallInput{Title: strings.TrimSpace(run.Arguments), ThreadRootID: run.ThreadRootID}
	posted, err := c.s.CreateCall(ctx, at.Channel.ID, in)
	if meetings.IsNotConnected(err) {
		tool, terr := c.s.toolFor(ctx, at.Caller.UserID, "")
		if terr != nil {
			return module.SlashResult{}, true, terr
		}
		return module.SlashResult{Visibility: module.SlashPrivate, Markdown: c.s.connectMarkdown(tool, at, in)}, true, nil
	}
	if err != nil {
		return module.SlashResult{}, true, err
	}
	return module.SlashResult{Visibility: module.SlashPublic, MessageID: posted.Message.ID}, true, nil
}

// connectMarkdown is the private answer of a person who must connect
// first: a link to the web app's page that connects and then creates the
// call. It is English, as every built-in's answer to an API caller; the
// web app shows its own.
func (s *Service) connectMarkdown(tool meetings.Tool, at module.SlashContext, in CallInput) string {
	q := url.Values{"tool": {string(tool)}, "channel": {at.Channel.ID.String()}}
	if in.Title != "" {
		q.Set("title", in.Title)
	}
	if in.ThreadRootID != (uuid.UUID{}) {
		q.Set("thread", in.ThreadRootID.String())
	}
	link := strings.TrimRight(s.PublicURL, "/") + "/meetings/connect?" + q.Encode()
	return "Connect your " + tool.Name() + " account to start the call: [Connect " + tool.Name() + "](" + link + ")"
}

// allowed says whether /meet is offered and runs: a caller who may create
// calls (meetings:write, createMeetingCall's, which the command needs too
// as it runs under runCommand's tag), in a conversation that takes a
// card the server can read.
func allowed(at module.SlashContext) bool {
	return at.Caller.Allows(identity.ScopeMeetingsWrite) && !at.Channel.Archived() && !at.Channel.Encrypted && !at.Channel.Deactivated
}

var _ module.SlashCommands = Commands{}
