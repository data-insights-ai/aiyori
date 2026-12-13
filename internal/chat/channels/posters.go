// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package channels

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/chat"
)

// SetPosters makes posters a channel's poster list, which decides who
// writes in it as an announcement channel (chat.Posting); owners and
// admins set it, in any posting mode, so a channel is ready before it
// becomes one. An account must be one the caller may bring into a
// conversation (Kernel.Active) and a group one that exists, checked for
// those it adds only: one already named stays while it is disabled or
// another's personal assistant. At most
// chat.MaxPosters, each once. The change is audited with the ids added
// and removed and announced as channel.updated, so open clients read
// again who may post.
func (s *Service) SetPosters(ctx context.Context, channelID uuid.UUID, posters []chat.Poster) ([]chat.Poster, error) {
	posters, err := checkPosters(posters)
	if err != nil {
		return nil, err
	}
	a, err := s.k.AccessTo(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if err := a.Manage(); err != nil {
		return nil, err
	}
	var before []chat.Poster
	err = chat.InTxAs(ctx, s.k, func(ctx context.Context, tx Store, events *chat.Events) error {
		// The channel's lock orders two lists set at once, and the
		// caller's right is checked again on it.
		if _, err := relock(ctx, tx, &a); err != nil {
			return err
		}
		if before, err = tx.ChannelPosters(ctx, channelID); err != nil {
			return err
		}
		// Only who is new is checked: one named before stays while it is
		// disabled or a personal assistant the caller could not add.
		// Identity and the groups answer in this transaction (ctx).
		if err := s.known(ctx, added(before, posters)); err != nil {
			return err
		}
		if err := tx.SetChannelPosters(ctx, channelID, posters, s.k.Now()); err != nil {
			return err
		}
		events.Add(chat.ChannelEvent(chat.ChannelUpdated, channelID))
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.k.Record(ctx, a.Caller, audit.ChannelPostersChanged, chat.ChannelTarget(channelID), posterChanges(before, posters))
	return s.store.ChannelPosters(ctx, channelID)
}

// checkPosters checks a poster list's shape and drops repeats.
func checkPosters(posters []chat.Poster) ([]chat.Poster, error) {
	out := make([]chat.Poster, 0, len(posters))
	for _, p := range posters {
		if p.Kind != chat.PosterAccount && p.Kind != chat.PosterGroup {
			return nil, fmt.Errorf("%w: posters: kind is account or group", chat.ErrInvalidInput)
		}
		if p.ID == (uuid.UUID{}) {
			return nil, fmt.Errorf("%w: posters: id is required", chat.ErrInvalidInput)
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if len(out) > chat.MaxPosters {
		return nil, fmt.Errorf("%w: posters: at most %d", chat.ErrInvalidInput, chat.MaxPosters)
	}
	return out, nil
}

// known checks that every account is one the caller may bring in and
// every group exists, so a list names nobody the caller could not see.
func (s *Service) known(ctx context.Context, posters []chat.Poster) error {
	var accounts, groups []uuid.UUID
	for _, p := range posters {
		if p.Kind == chat.PosterAccount {
			accounts = append(accounts, p.ID)
		} else {
			groups = append(groups, p.ID)
		}
	}
	if len(accounts) > 0 {
		if err := s.k.Active(ctx, accounts); err != nil {
			return err
		}
	}
	if len(groups) == 0 {
		return nil
	}
	names, err := s.k.GroupNames(ctx, groups)
	if err != nil {
		return fmt.Errorf("look up the groups: %w", err)
	}
	for _, id := range groups {
		if _, ok := names[id]; !ok {
			return fmt.Errorf("%w: posters: no group %s", chat.ErrInvalidInput, id)
		}
	}
	return nil
}

// added are the posters of after that before does not name.
func added(before, after []chat.Poster) []chat.Poster {
	return slices.DeleteFunc(slices.Clone(after), func(p chat.Poster) bool { return slices.Contains(before, p) })
}

// posterChanges are the audit's details of a poster list's change: the
// ids added and removed, as kind:id, and how many it names now.
func posterChanges(before, after []chat.Poster) map[string]string {
	var added, removed []string
	for _, p := range after {
		if !slices.Contains(before, p) {
			added = append(added, string(p.Kind)+":"+p.ID.String())
		}
	}
	for _, p := range before {
		if !slices.Contains(after, p) {
			removed = append(removed, string(p.Kind)+":"+p.ID.String())
		}
	}
	return map[string]string{"added": strings.Join(added, ","), "removed": strings.Join(removed, ","), "count": strconv.Itoa(len(after))}
}
