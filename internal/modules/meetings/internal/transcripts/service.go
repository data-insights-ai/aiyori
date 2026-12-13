// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package transcripts fetches a meeting's transcript with its feed's
// tokens, or a followed call's with its person's, and posts it in the
// feed's or the call's channel: the imports a tool's event or a person
// queues, the worker that imports them, and the transcript's text and
// parts.
package transcripts

import (
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/connections"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/feeds"
)

// Service imports the transcripts on the module's facade, through the
// feeds whose tokens it fetches with.
type Service struct {
	*meetings.Service
	feeds *feeds.Service
	conns *connections.Service
}

// NewService returns the part on the module's facade, its feeds and the
// people's connections, with whose grant it imports their calls'
// transcripts.
func NewService(core *meetings.Service, f *feeds.Service, c *connections.Service) *Service {
	return &Service{Service: core, feeds: f, conns: c}
}
