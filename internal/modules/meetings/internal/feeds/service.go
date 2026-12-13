// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package feeds is a channel's connection to an account at a meeting
// tool: the sign-in at the tool that creates a feed, the feed's settings,
// its removal, its sealed tokens and their renewal (internal/grants), and
// the check that the person who connected it still may.
package feeds

import (
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/grants"
)

// Service manages the feeds on the module's facade.
type Service struct {
	*meetings.Service
	grants grants.Keeper
}

// NewService returns the part on the module's facade.
func NewService(core *meetings.Service) *Service {
	return &Service{Service: core, grants: grants.New(core)}
}
