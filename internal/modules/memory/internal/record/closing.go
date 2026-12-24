// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package record

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
)

// errClosed: the entry is closed already.
var errClosed = errors.New("memory: the entry is closed")

// Close closes questions that were answered and action items that are done
// as an assistant, which reads that in the conversation: only in a channel
// that acts, for a person who may post there, since a closing has no
// proposal to wait as (docs/explanation/documents-and-polls.md, "Upkeep").
// Each entry says who closed it, and a person opens it again. One that is
// closed already, or changed meanwhile, is left as it is; the entries it
// closed are returned.
func (s *Service) Close(ctx context.Context, in memory.Closing) ([]memory.Entry, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return nil, err
	}
	if len(in.Entries) == 0 || len(in.Entries) > memory.MaxPerProposal {
		return nil, fmt.Errorf("%w: entries: 1 to %d", memory.ErrInvalidInput, memory.MaxPerProposal)
	}
	if err := s.recordable(ctx, in.ChannelID); err != nil {
		return nil, err
	}
	by, err := s.byOf(ctx, p.UserID, memory.Proposal{})
	if err != nil {
		return nil, err
	}
	if by.Kind != memory.ByAssistant {
		return nil, fmt.Errorf("%w: an assistant closes entries this way; a person changes each", memory.ErrForbidden)
	}
	autonomy, err := s.Chat.Autonomy(ctx, in.ChannelID)
	if err != nil {
		return nil, err
	}
	if autonomy != identity.AutonomyAct || !s.judge().MayPost(ctx, in.For, in.ChannelID) {
		return nil, fmt.Errorf("%w: a person closes the entries of this channel, where automation only proposes", memory.ErrForbidden)
	}
	var out []memory.Entry
	for _, id := range in.Entries {
		e, err := s.changeAs(ctx, p, id, func(_ identity.Principal, e memory.Entry) (memory.Entry, error) {
			return s.closed(e, in.ChannelID, p.UserID)
		})
		switch {
		case errors.Is(err, errClosed), errors.Is(err, memory.ErrConflict):
			continue
		case err != nil:
			return out, err
		}
		out = append(out, e)
	}
	return out, nil
}

// closed is e of the channel as the assistant by closes it.
func (s *Service) closed(e memory.Entry, channelID, by uuid.UUID) (memory.Entry, error) {
	if e.ChannelID != channelID {
		return memory.Entry{}, memory.ErrNotFound
	}
	if e.Closed() {
		return memory.Entry{}, errClosed
	}
	if !e.InEffect() || e.Kind == memory.KindDecision {
		return memory.Entry{}, fmt.Errorf("%w: only a question or an action item in effect is closed", memory.ErrInvalidInput)
	}
	e.ClosedAt, e.UpdatedAt, e.ClosedBy = s.Now(), s.Now(), by
	return e, nil
}
