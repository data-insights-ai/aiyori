// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package billing

import (
	"context"
	"errors"
	"log/slog"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
)

// KeyedProviders implements assistant.Billing: the providers of the keys
// the stored policy lets pay for the caller's assistants. Of channels'
// keys only those of channels the caller can read count, so the list
// says nothing about a channel the caller cannot see.
func (s *Service) KeyedProviders(ctx context.Context) (map[string]bool, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	policy, err := s.store.Policy(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	if policy != PolicyChannelAndUser {
		if err := s.addProviders(ctx, out, runs.ScopeOrganization, nil); err != nil {
			return nil, err
		}
		if fallback := s.fallbackProvider(ctx); fallback != "" {
			out[fallback] = true
		}
	}
	if policy == PolicyOrganization {
		return out, nil
	}
	if err := s.addProviders(ctx, out, runs.ScopePerson, []uuid.UUID{p.UserID}); err != nil {
		return nil, err
	}
	return out, s.addReadableChannels(ctx, out)
}

func (s *Service) addProviders(ctx context.Context, out map[string]bool, scope runs.KeyScope, owners []uuid.UUID) error {
	keys, err := s.store.Keys(ctx, scope, owners)
	for _, k := range keys {
		out[k.Provider] = true
	}
	return err
}

// addReadableChannels adds the providers of the keys of channels the
// caller can read.
func (s *Service) addReadableChannels(ctx context.Context, out map[string]bool) error {
	keys, err := s.store.Keys(ctx, runs.ScopeChannel, nil)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if out[k.Provider] {
			continue
		}
		_, err := s.channels.Channel(ctx, k.OwnerID)
		switch {
		case err == nil:
			out[k.Provider] = true
		case !errors.Is(err, chat.ErrNotFound) && !errors.Is(err, chat.ErrForbidden):
			return err
		}
	}
	return nil
}

// fallbackProvider is the provider of the fallback key: the configured
// one where the key is, else the one the work role announced. An
// announcement that cannot be read counts as none, so a Redis outage
// only shows the provider's models as unpaid.
func (s *Service) fallbackProvider(ctx context.Context) string {
	switch {
	case s.fallback != nil:
		return s.fallback.Provider
	case s.announced != nil:
		provider, err := s.announced.FallbackProvider(ctx)
		if err != nil {
			s.logger.WarnContext(ctx, "fallback key announcement not read", slog.Any("error", err))
			return ""
		}
		return provider
	}
	return ""
}
