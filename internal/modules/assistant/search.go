// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package assistant

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// WorkspaceSearcher is the workspace search of the API in serve
// (internal/embeddings).
type WorkspaceSearcher interface {
	Search(ctx context.Context, q string, limit int) (search.WorkspacePage, error)
}

// WithWorkspaceSearch answers searchWorkspace with ws.
func WithWorkspaceSearch(ws WorkspaceSearcher) Option { return func(s *Service) { s.workspace = ws } }

// SearchWorkspace finds the messages that answer a question for the
// caller (WorkspaceSearch); ErrNotFound without the search.
func (s *Service) SearchWorkspace(ctx context.Context, q string, limit int) (search.WorkspacePage, error) {
	if s.workspace == nil {
		return search.WorkspacePage{}, ErrNotFound
	}
	return s.workspace.Search(ctx, q, limit)
}
