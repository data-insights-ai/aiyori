// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package gifs

import (
	"context"
	"fmt"

	"github.com/data-insights-ai/aiyori/internal/module"
)

// command is /gif, a built-in of the composer's menu while GIF search is
// on: the composer searches (Search) and sends the chosen GIF's Markdown
// with the message, so running it on the server points there. Its
// description is English; the web app shows it in the person's language by name.
var command = module.SlashCommand{Name: "gif", Description: "Find a GIF for your message.", ArgumentHint: "<search>", Source: module.SlashBuiltin}

// Commands is the module's slash commands (module.Provides.SlashCommands).
type Commands struct{ s *Service }

// NewCommands lists /gif through s.
func NewCommands(s *Service) Commands { return Commands{s} }

// Commands implements module.SlashCommands: /gif posts a message, so not
// in an encrypted or archived channel, and only while GIF search is on.
func (c Commands) Commands(ctx context.Context, at module.SlashContext) ([]module.SlashCommand, error) {
	if !allowed(at) || !c.s.On(ctx) {
		return nil, nil
	}
	return []module.SlashCommand{command}, nil
}

// Run implements module.SlashCommands.
func (c Commands) Run(_ context.Context, at module.SlashContext, run module.SlashRun) (module.SlashResult, bool, error) {
	if run.Name != command.Name {
		return module.SlashResult{}, false, nil
	}
	if !allowed(at) {
		return module.SlashResult{}, true, ErrForbidden
	}
	return module.SlashResult{}, true, fmt.Errorf("%w: name: /gif searches through searchGifs (GET /api/v1/gifs); post a result's markdown", ErrInvalidInput)
}

// Names implements module.SlashCommands: /gif, also while GIF search is
// off, as an admin may turn it on.
func (Commands) Names(context.Context) ([]string, error) { return []string{command.Name}, nil }

func allowed(at module.SlashContext) bool { return !at.Channel.Archived() && !at.Channel.Encrypted }

var _ module.SlashCommands = Commands{}
