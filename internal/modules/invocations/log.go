// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package invocations

import (
	"context"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/modules/invocations/internal/calllog"
)

// LogFilter narrows the log to some agents or one conversation.
type LogFilter = calllog.Filter

// LogPage is one page of the log, newest first.
type LogPage = calllog.Page

// AdminLog is every invocation, by ids, for an admin, narrowed to one
// agent or one conversation when they are set.
func (s *Service) AdminLog(ctx context.Context, agent, channel, after uuid.UUID, limit int) (LogPage, error) {
	return s.log.AdminLog(ctx, agent, channel, after, limit)
}

// OwnerLog is the invocations of an agent the caller owns, as its owner
// may see them.
func (s *Service) OwnerLog(ctx context.Context, agent, after uuid.UUID, limit int) (LogPage, error) {
	return s.log.OwnerLog(ctx, agent, after, limit)
}
