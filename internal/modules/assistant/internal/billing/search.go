// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/embeddings"
)

// Embeddings drops the vectors of the workspace search when its model
// changes (chat.Service answers it).
type Embeddings interface {
	ResetEmbeddings(ctx context.Context) error
}

// SearchModel returns the organization's embedding model for the
// workspace search to everyone signed in, so people know whether a search
// finds by meaning; zero while it is off.
func (s *Service) SearchModel(ctx context.Context) (embeddings.SearchModel, error) {
	if _, err := identity.PrincipalFrom(ctx); err != nil {
		return embeddings.SearchModel{}, err
	}
	return s.store.SearchModel(ctx)
}

// CurrentSearchModel implements assistant.SearchSettings: the model,
// without a caller, for the roles that embed and search.
func (s *Service) CurrentSearchModel(ctx context.Context) (embeddings.SearchModel, error) {
	return s.store.SearchModel(ctx)
}

// SetSearchModel sets the organization's embedding model, one of the
// catalog's, or turns the search off with the zero model; admins only.
// Whatever the model was, a change drops every vector and queues every
// message again (chat's ResetEmbeddings), so no vector of an earlier model
// stays and the new one embeds them all, paid as embeddings are.
func (s *Service) SetSearchModel(ctx context.Context, m embeddings.SearchModel) (embeddings.SearchModel, error) {
	caller, err := admin(ctx)
	if err != nil {
		return embeddings.SearchModel{}, err
	}
	if m.On() {
		if _, ok := s.models.Catalog().Embedder(m.Provider, m.Model); !ok {
			return embeddings.SearchModel{}, invalid("model", "an embedding model of listAssistantModels with purpose search")
		}
	} else {
		m = embeddings.SearchModel{}
	}
	was, err := s.store.SearchModel(ctx)
	if err != nil {
		return embeddings.SearchModel{}, err
	}
	if was == m {
		return m, nil
	}
	ch, err := s.changed(ctx)
	if err != nil {
		return embeddings.SearchModel{}, err
	}
	if err := s.store.SetSearchModel(ctx, m, caller.UserID, s.now(), ch); err != nil {
		return embeddings.SearchModel{}, err
	}
	if s.vectors != nil {
		if err := s.vectors.ResetEmbeddings(ctx); err != nil {
			return embeddings.SearchModel{}, err
		}
	}
	s.note(ctx, audit.AISearchUpdated, "ai-search", map[string]string{"provider": m.Provider, "model": m.Model})
	return m, nil
}
