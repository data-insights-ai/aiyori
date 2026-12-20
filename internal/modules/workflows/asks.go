// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"context"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Asked is an ask step's question as it waits for one person to answer
// at its message (notify's listProposals, kind ask).
type Asked struct {
	// MessageID is the question, which is the step's effect.
	MessageID    uuid.UUID
	RunID        uuid.UUID
	ChannelID    uuid.UUID
	ThreadRootID uuid.UUID
	// AccountID is who asked: the workflow's account, or a person's own
	// workflow's person, who posts its steps (the column keeps the name).
	AccountID uuid.UUID
	CreatedAt time.Time
	// ExpiresAt is the step's deadline.
	ExpiresAt time.Time
}

// AskStore keeps whom an ask step waits for.
type AskStore interface {
	// SetAsked makes the people the ask of a.MessageID waits for exactly
	// people (none once it ended), and tells each whose list changed
	// (waiting.EventChanged on their user:<id>) in its transaction.
	SetAsked(ctx context.Context, a Asked, people []uuid.UUID) error
	// AskedOf lists up to limit asks that wait for person, whose step
	// still runs in an open run, by creation then message, behind the one
	// created at afterAt with afterID, in channelID when it is not zero.
	AskedOf(ctx context.Context, person, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]Asked, error)
	// AskedOne is the ask of messageID that waits for person; ErrNotFound
	// for none.
	AskedOne(ctx context.Context, person, messageID uuid.UUID) (Asked, error)
}

// Asking lists up to limit of the workflows' questions that wait for the
// caller's answer, oldest first, as AskedOf; a key without workflow:read,
// or limited to other channels, lists none.
func (s *Service) Asking(ctx context.Context, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]Asked, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || !p.Allows(identity.ScopeWorkflowRead) || channelID != (uuid.UUID{}) && !p.Reaches(channelID) {
		return nil, err
	}
	var out []Asked
	for len(out) < limit {
		page, err := s.p.Store.AskedOf(ctx, p.UserID, channelID, afterAt, afterID, limit)
		if err != nil || len(page) == 0 {
			return out, err
		}
		for _, a := range page {
			if p.Reaches(a.ChannelID) && len(out) < limit {
				out = append(out, a)
			}
		}
		last := page[len(page)-1]
		afterAt, afterID = last.CreatedAt, last.MessageID
		if len(page) < limit {
			return out, nil
		}
	}
	return out, nil
}

// Asks is a question of messageID that waits for the caller's answer;
// ErrNotFound for any other, and for a key without workflow:read.
func (s *Service) Asks(ctx context.Context, messageID uuid.UUID) (Asked, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Asked{}, err
	}
	if !p.Allows(identity.ScopeWorkflowRead) {
		return Asked{}, ErrNotFound
	}
	a, err := s.p.Store.AskedOne(ctx, p.UserID, messageID)
	if err == nil && !p.Reaches(a.ChannelID) {
		err = ErrNotFound
	}
	return a, err
}
