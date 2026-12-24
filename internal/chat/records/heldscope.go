// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package records

import (
	"context"
	"slices"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/chat"
)

// HeldAmong lists which of the messages ids the holds in force keep, for a
// module that removes what it derived from messages (a channel's record,
// an assistant's summary) by retention, an erasure or a person's request:
// it keeps what this names, so one rule decides (chat.Hold.Covers). The
// caller holds chat.HoldsLock shared in its own transaction around the
// question and its removal. It checks no caller.
func (s *Service) HeldAmong(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	held, err := s.k.Held(ctx)
	if err != nil || len(held) == 0 || len(ids) == 0 {
		return []uuid.UUID{}, err
	}
	return s.store.HeldAmong(ctx, ids, held)
}

// HeldThreads lists which of roots, first messages of threads, the holds in
// force keep in any message of their thread, for a module whose content
// goes with a thread. The caller holds chat.HoldsLock as for HeldAmong. It
// checks no caller.
func (s *Service) HeldThreads(ctx context.Context, roots []uuid.UUID) ([]uuid.UUID, error) {
	held, err := s.k.Held(ctx)
	if err != nil || len(held) == 0 || len(roots) == 0 {
		return []uuid.UUID{}, err
	}
	return s.store.HeldThreads(ctx, roots, held)
}

// HeldThreadsBy is HeldThreads for one hold, for a module's part of its
// export. It checks no caller.
func (s *Service) HeldThreadsBy(ctx context.Context, hold chat.Hold, roots []uuid.UUID) ([]uuid.UUID, error) {
	if len(roots) == 0 {
		return []uuid.UUID{}, nil
	}
	return s.store.HeldThreads(ctx, roots, chat.Held{hold})
}

// HeldBy lists which of the messages ids hold covers, for a module's part
// of the hold's export. It checks no caller.
func (s *Service) HeldBy(ctx context.Context, hold chat.Hold, ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return []uuid.UUID{}, nil
	}
	return s.store.HeldAmong(ctx, ids, chat.Held{hold})
}

// HeldScope is what the holds in force keep of what a module keeps by
// conversation and person rather than by message (an assistant's
// workspace files): the channels a hold names, the direct conversations
// of its custodians, and the custodians. It ignores a hold's time bounds,
// so it keeps more rather than less. Both lists are non-nil.
type HeldScope struct {
	Channels, Custodians []uuid.UUID
}

// HeldScope reads the holds in force as a HeldScope. The caller holds
// chat.HoldsLock shared in its own transaction around the question and
// its removal. It checks no caller.
func (s *Service) HeldScope(ctx context.Context) (HeldScope, error) {
	held, err := s.k.Held(ctx)
	if err != nil {
		return HeldScope{}, err
	}
	return s.scopeOf(ctx, held)
}

// ScopeOf is the HeldScope of one hold, for a module's part of its export.
// It checks no caller.
func (s *Service) ScopeOf(ctx context.Context, hold chat.Hold) (HeldScope, error) {
	return s.scopeOf(ctx, chat.Held{hold})
}

func (s *Service) scopeOf(ctx context.Context, held chat.Held) (HeldScope, error) {
	out := HeldScope{Channels: []uuid.UUID{}, Custodians: []uuid.UUID{}}
	for _, h := range held {
		out.Channels = append(out.Channels, h.Channels...)
		out.Custodians = append(out.Custodians, h.Custodians...)
	}
	slices.SortFunc(out.Custodians, uuid.UUID.Compare)
	out.Custodians = slices.Compact(out.Custodians)
	for _, person := range out.Custodians {
		direct, err := s.store.DirectChannelsOf(ctx, person)
		if err != nil {
			return HeldScope{}, err
		}
		for _, c := range direct {
			out.Channels = append(out.Channels, c.ID)
		}
	}
	slices.SortFunc(out.Channels, uuid.UUID.Compare)
	out.Channels = slices.Compact(out.Channels)
	return out, nil
}
