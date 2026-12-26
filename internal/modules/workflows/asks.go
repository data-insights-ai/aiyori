// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package workflows

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"strconv"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/notify"
)

// What waits for a person in the workflows (notify's listProposals): an
// ask step's question (kind ask), answered at its message, and a version
// whose calls wait for its confirmer (kind callConfirm), confirmed in a
// browser session (confirmWorkflow). Neither is accepted there.

// Asked is an ask step's question as it waits for one person to answer
// at its message (notify's listProposals, kind ask).
type Asked struct {
	// MessageID is the question, which is the step's effect but where
	// EffectID names another: a connector call's question, one message per
	// person asked.
	MessageID    uuid.UUID
	EffectID     uuid.UUID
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

// SameQuestion reports whether the message id asks what a's does: their
// ids are equal but for the time (chat.MessageIDAt).
func (a Asked) SameQuestion(id uuid.UUID) bool { return bytes.Equal(a.MessageID[6:], id[6:]) }

// Unconfirmed is a version whose calls wait for the one who confirms
// them (Confirmer) as long as a run of it is open (listProposals, kind
// callConfirm).
type Unconfirmed struct {
	ID         uuid.UUID
	WorkflowID uuid.UUID
	Version    int
	PersonID   uuid.UUID
	// ChannelID is a channel workflow's channel; zero for a workspace
	// workflow.
	ChannelID uuid.UUID
	// AccountID is the workflow's account, else who wrote the version.
	AccountID uuid.UUID
	CreatedAt time.Time
	// Name and Scope are the workflow's, set by the service.
	Name  string
	Scope Scope
}

// Review is a workflow that waits for a person to check and enable it
// (listProposals, kind workflowReview): their own, which the upgrade
// copied paused from a recurring task whose limits a workflow does not
// keep (ErrorReview), or a draft proposed to them (drafts.go).
type Review struct {
	WorkflowID uuid.UUID
	Name       string
	CreatedAt  time.Time
	// Draft says it was proposed, by ProposedBy, for ChannelID when it is a
	// channel's.
	Draft      bool
	ProposedBy uuid.UUID
	ChannelID  uuid.UUID
}

// AskStore keeps whom an ask step or an unconfirmed version waits for.
type AskStore interface {
	// SetAsked makes the people the ask of a.MessageID waits for exactly
	// people (none once it ended), and tells each whose list changed
	// (waiting.EventChanged on their user:<id>) in its transaction.
	SetAsked(ctx context.Context, a Asked, people []uuid.UUID) error
	// NoteQuestion is SetAsked for a question of a.EffectID not yet noted,
	// about to be posted, and returns its message: a.MessageID, or the one
	// noted meanwhile that asks the same, its id equal but for the time
	// (chat.MessageIDAt), and is none of before, so jobs that meet post one.
	NoteQuestion(ctx context.Context, a Asked, people, before []uuid.UUID) (uuid.UUID, error)
	// Questions are the messages that asked for the effect of a run's step
	// (Asked.EffectID) and still wait for someone.
	Questions(ctx context.Context, runID, effectID uuid.UUID) ([]uuid.UUID, error)
	// AskedOf lists up to limit asks that wait for person, whose step
	// still runs in an open run, by creation then message, behind the one
	// created at afterAt with afterID, in channelID when it is not zero.
	AskedOf(ctx context.Context, person, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]Asked, error)
	// AskedOne is the ask of messageID that waits for person; ErrNotFound
	// for none.
	AskedOne(ctx context.Context, person, messageID uuid.UUID) (Asked, error)
	// UnconfirmedOf lists up to limit versions that wait for person, with
	// an open run, as AskedOf. MoveRun keeps them (RunEvent.Unconfirmed),
	// Confirm takes the version's, each telling the person in its
	// transaction.
	UnconfirmedOf(ctx context.Context, person, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]Unconfirmed, error)
	// UnconfirmedOne is the version of id that waits for person;
	// ErrNotFound for none.
	UnconfirmedOne(ctx context.Context, person, id uuid.UUID) (Unconfirmed, error)
	// Reviewing lists up to limit of the workflows that wait for person to
	// check and enable them, their own the upgrade copied (ErrorReview) and
	// the drafts proposed to them, by creation then id, behind the one
	// created at afterAt with afterID, in channelID when it is not zero. A copy tells the person, and so
	// does each change of one (Event.Review), in its transaction.
	Reviewing(ctx context.Context, person, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]Review, error)
	// ReviewingOne is the one of id that Reviewing lists for person;
	// ErrNotFound for any other.
	ReviewingOne(ctx context.Context, person, id uuid.UUID) (Review, error)
}

// UnconfirmedOf is version of w as it waits for to, who confirms its
// calls, from at; none when nobody may.
func UnconfirmedOf(w Workflow, to uuid.UUID, version int, at time.Time) []Unconfirmed {
	if to == (uuid.UUID{}) {
		return nil
	}
	channelID := w.ChannelID
	if w.Workspace() {
		channelID = uuid.UUID{}
	}
	return []Unconfirmed{{
		ID: notify.DerivedID(w.ID, "callConfirm "+strconv.Itoa(version), to), WorkflowID: w.ID, Version: version, PersonID: to,
		ChannelID: channelID, AccountID: cmp.Or(w.AccountID, w.WrittenBy, to), CreatedAt: at,
	}}
}

// Asking lists up to limit of the workflows' questions that wait for the
// caller's answer, oldest first, as AskedOf; a key without workflow:read,
// or limited to other channels, lists none.
func (s *Service) Asking(ctx context.Context, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]Asked, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || !p.Allows(identity.ScopeWorkflowRead) || channelID != (uuid.UUID{}) && !p.Reaches(channelID) {
		return nil, err
	}
	return filtered(afterAt, afterID, limit,
		func(at time.Time, id uuid.UUID) ([]Asked, error) {
			return s.p.Store.AskedOf(ctx, p.UserID, channelID, at, id, limit)
		},
		func(a Asked) (time.Time, uuid.UUID) { return a.CreatedAt, a.MessageID },
		func(a Asked) (Asked, bool, error) { return a, p.Reaches(a.ChannelID), nil })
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

// Unconfirming lists up to limit versions whose calls wait for the
// caller's confirmation, oldest first, as UnconfirmedOf: each one the
// caller still confirms (stillConfirms) in a channel they reach. A key
// without workflow:read lists none; a workspace workflow's has no
// channel, which a key limited to channels does not reach.
func (s *Service) Unconfirming(
	ctx context.Context, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int,
) ([]Unconfirmed, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || !p.Allows(identity.ScopeWorkflowRead) || channelID != (uuid.UUID{}) && !p.Reaches(channelID) {
		return nil, err
	}
	return filtered(afterAt, afterID, limit,
		func(at time.Time, id uuid.UUID) ([]Unconfirmed, error) {
			return s.p.Store.UnconfirmedOf(ctx, p.UserID, channelID, at, id, limit)
		},
		func(u Unconfirmed) (time.Time, uuid.UUID) { return u.CreatedAt, u.ID },
		func(u Unconfirmed) (Unconfirmed, bool, error) {
			ok, err := s.stillConfirms(ctx, p, &u)
			return u, ok, err
		})
}

// UnconfirmedOne is a version of id whose calls wait for the caller's
// confirmation, as Unconfirming lists it; ErrNotFound for any other.
func (s *Service) UnconfirmedOne(ctx context.Context, id uuid.UUID) (Unconfirmed, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Unconfirmed{}, err
	}
	if !p.Allows(identity.ScopeWorkflowRead) {
		return Unconfirmed{}, ErrNotFound
	}
	u, err := s.p.Store.UnconfirmedOne(ctx, p.UserID, id)
	if err != nil {
		return Unconfirmed{}, err
	}
	still, err := s.stillConfirms(ctx, p, &u)
	if err == nil && !still {
		err = ErrNotFound
	}
	return u, err
}

// stillConfirms reports whether p confirms u's version now, as Confirm
// lets them: it is the workflow's current one and p its confirmer. It names u after its workflow.
func (s *Service) stillConfirms(ctx context.Context, p identity.Principal, u *Unconfirmed) (bool, error) {
	if !p.Reaches(u.ChannelID) {
		return false, nil
	}
	w, err := s.p.Store.Workflow(ctx, u.WorkflowID)
	if errors.Is(err, ErrNotFound) || err == nil && w.Version != u.Version {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	confirmer, err := s.Confirmer(ctx, w, u.Version)
	if err != nil || confirmer != p.UserID {
		return false, err
	}
	u.Name, u.Scope = w.Name, w.Scope
	return true, nil
}

// filtered pages through fetch behind (afterAt, afterID) until limit
// items pass keep, as keep returns them, or fetch has no more: the store pages before the
// service's checks, which a page shorter than limit must not hide.
func filtered[T any](
	afterAt time.Time, afterID uuid.UUID, limit int,
	fetch func(time.Time, uuid.UUID) ([]T, error), key func(T) (time.Time, uuid.UUID), keep func(T) (T, bool, error),
) ([]T, error) {
	var out []T
	for len(out) < limit {
		page, err := fetch(afterAt, afterID)
		if err != nil || len(page) == 0 {
			return out, err
		}
		for _, it := range page {
			kept, ok, err := keep(it)
			if err != nil {
				return nil, err
			}
			if ok && len(out) < limit {
				out = append(out, kept)
			}
		}
		afterAt, afterID = key(page[len(page)-1])
		if len(page) < limit {
			return out, nil
		}
	}
	return out, nil
}

// Reviewing lists up to limit of the workflows that wait for the caller to
// check and enable them, oldest first: all, or the drafts of channelID. A
// key without workflow:read, or one limited to channels, lists none.
func (s *Service) Reviewing(ctx context.Context, channelID uuid.UUID, afterAt time.Time, afterID uuid.UUID, limit int) ([]Review, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil || !p.Allows(identity.ScopeWorkflowRead) || !p.Reaches(uuid.UUID{}) {
		return nil, err
	}
	return s.p.Store.Reviewing(ctx, p.UserID, channelID, afterAt, afterID, limit)
}

// ReviewingOne is the workflow or draft id as Reviewing lists it;
// ErrNotFound for any other.
func (s *Service) ReviewingOne(ctx context.Context, id uuid.UUID) (Review, error) {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return Review{}, err
	}
	if !p.Allows(identity.ScopeWorkflowRead) || !p.Reaches(uuid.UUID{}) {
		return Review{}, ErrNotFound
	}
	return s.p.Store.ReviewingOne(ctx, p.UserID, id)
}
