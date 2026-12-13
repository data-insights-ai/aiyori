// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package oauth

import (
	"context"
	"fmt"

	"github.com/bds421/rho-kit/auth/oauth2/server/v2"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Open is identity.ErrNotFound while the workspace lets no MCP client
// sign in: then nothing advertises the server, and its endpoints answer
// as if they did not exist.
func (s *Service) Open(ctx context.Context) error {
	w, err := s.store.Workspace(ctx)
	if err != nil {
		return fmt.Errorf("read the workspace: %w", err)
	}
	if w.MCPOAuth == identity.MCPOAuthOff {
		return identity.ErrNotFound
	}
	return nil
}

// ServerMetadata is the authorization server's metadata document (RFC
// 8414); identity.ErrNotFound while the workspace's mcpOAuth is off.
func (s *Service) ServerMetadata(ctx context.Context) (server.ServerMetadata, error) {
	if err := s.Open(ctx); err != nil {
		return server.ServerMetadata{}, err
	}
	return s.server.ServerMetadata(), nil
}

// ResourceMetadata is the MCP endpoint's protected resource metadata (RFC
// 9728); identity.ErrNotFound while the workspace's mcpOAuth is off.
func (s *Service) ResourceMetadata(ctx context.Context) (server.ResourceMetadata, error) {
	if err := s.Open(ctx); err != nil {
		return server.ResourceMetadata{}, err
	}
	return s.server.ResourceMetadata(), nil
}
