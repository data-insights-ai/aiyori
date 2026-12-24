// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"context"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Kind, Scope and FindTexts implement search.Texts: the search finds the
// entries in effect, never a proposal that waits.
func (s *Service) Kind() search.TextKind { return search.TextEntry }

// Scope is what an API key needs to read the record.
func (s *Service) Scope() string { return identity.ScopeMemoryRead }

// FindTexts lists the entries with the words of q.
func (s *Service) FindTexts(ctx context.Context, q search.TextQuery) ([]search.TextHit, error) {
	entries, err := s.Store.FindEntries(ctx, q)
	out := make([]search.TextHit, len(entries))
	for i, e := range entries {
		out[i] = search.TextHit{
			Kind: search.TextEntry, ID: e.ID, ChannelID: e.ChannelID, MessageID: e.MessageID, EntryKind: string(e.Kind), Text: e.Text, At: e.UpdatedAt,
		}
	}
	return out, err
}
