// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package notices is the mails a person must get about their account
// (identity.Notice), as the delivery module's worker sends them: a
// person's pending ones, each claimed by one worker at a time, forgotten
// once it went, tried again until it is given up, which is audited. It is
// a part of identity's core on its Kernel; the notices are written by the
// change they tell of (Kernel.Notify). It checks no caller: only the
// worker, which hears identity's events, asks.
package notices

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// Store is identity's store with the notices to send.
// internal/identity/postgres implements it.
type Store interface {
	identity.Store
	// ClaimNotices lists a person's notices to send, oldest first, locked
	// until the transaction ends; those another transaction holds are
	// left out.
	ClaimNotices(ctx context.Context, userID uuid.UUID) ([]identity.Notice, error)
	// CountNoticeAttempt counts one more attempt at a notice and returns
	// how many it took; identity.ErrNotFound when it is gone.
	CountNoticeAttempt(ctx context.Context, id uuid.UUID) (int, error)
	DeleteNotice(ctx context.Context, id uuid.UUID) error
}

// Service hands the notices to the worker that sends them.
type Service struct {
	kernel identity.Kernel
	store  Store
}

// New returns the part on core's Kernel and store.
func New(core *identity.Service, store Store) *Service {
	return &Service{kernel: core.Kernel(), store: store}
}

// Send sends the person's pending notices with send, in one transaction
// that holds them, so two workers that hear the same event never send a
// notice twice. One that went is forgotten. One send failed is counted
// and tried again with the job (the error), until it took maxAttempts;
// then it, and at once one without a recipient (identity.ErrNoRecipient),
// is given up and audited, so admins and an auditor see what the person
// was not told. A crash after a send and before the commit sends it again.
func (s *Service) Send(ctx context.Context, userID uuid.UUID, send func(context.Context, identity.Notice) error, maxAttempts int) error {
	var gaveUp []givenUp
	var failed error
	err := identity.InTxAs(ctx, s.kernel, func(ctx context.Context, tx Store) error {
		gaveUp, failed = nil, nil
		pending, err := tx.ClaimNotices(ctx, userID)
		if err != nil {
			return err
		}
		for _, n := range pending {
			sendErr := send(ctx, n)
			reason, again, err := settle(ctx, tx, n, sendErr, maxAttempts)
			if err != nil {
				return err
			}
			if again {
				failed = errors.Join(failed, fmt.Errorf("account notice %s: %w", n.ID, sendErr))
			}
			if reason != "" {
				gaveUp = append(gaveUp, givenUp{n, reason})
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, g := range gaveUp {
		s.kernel.Record(ctx, identity.Principal{}, audit.AccountMailFailed, identity.UserTarget(g.notice.UserID),
			map[string]string{"mail": string(g.notice.Kind), "reason": g.reason})
	}
	return failed
}

// givenUp is a notice given up, and why: send_failed or no_recipient.
type givenUp struct {
	notice identity.Notice
	reason string
}

// settle forgets n when it went, or gives it up with a reason when it has
// no recipient or failed maxAttempts times; otherwise it counts the
// attempt and says to try again.
func settle(ctx context.Context, tx Store, n identity.Notice, sendErr error, maxAttempts int) (string, bool, error) {
	reason := "send_failed"
	switch {
	case sendErr == nil:
		return "", false, forget(ctx, tx, n)
	case errors.Is(sendErr, identity.ErrNoRecipient):
		reason = "no_recipient"
	default:
		attempts, err := tx.CountNoticeAttempt(ctx, n.ID)
		if err != nil || attempts < maxAttempts {
			return "", err == nil, err
		}
	}
	return reason, false, forget(ctx, tx, n)
}

func forget(ctx context.Context, tx Store, n identity.Notice) error {
	if err := tx.DeleteNotice(ctx, n.ID); err != nil {
		return fmt.Errorf("forget the notice: %w", err)
	}
	return nil
}
