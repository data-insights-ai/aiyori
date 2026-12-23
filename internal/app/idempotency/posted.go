// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package idempotency

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"uuid"

	kitidem "github.com/bds421/rho-kit/data/v2/idempotency"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// A post names its message beside the key in its own transaction
// (api.Posting), so the message and the note commit together. A request
// lost after that commit, with its server or its connection to the store,
// keeps no answer and its lock ends (lockFor); the retry then finds the
// note and answers with the message instead of posting it again.

// noted is the message a key's request posted and that request's body.
type noted struct {
	message uuid.UUID
	body    []byte
}

// memory holds the notes of a store without a database.
type memory struct {
	mu    sync.Mutex
	notes map[string]noted
}

// begin records who asked with key, whose lock token was just taken, and
// gives the request's Posting what an earlier one posted. It reports
// whether the request goes on: not with another body than the one that
// posted, nor once that message was edited or deleted, whose 410 the key
// then keeps for the middleware to answer with.
func (k *Kept) begin(ctx context.Context, key, token string, fingerprint []byte, ttl time.Duration) (mismatch, ok bool, err error) {
	was, err := k.recordAsker(ctx, key, ttl)
	if err != nil {
		return false, false, fmt.Errorf("record who asked: %w", err)
	}
	if was.message == (uuid.UUID{}) {
		api.PostingOf(ctx).Begin(key, uuid.UUID{}, func(ctx context.Context, id uuid.UUID) error {
			return k.note(ctx, key, noted{message: id, body: fingerprint})
		})
		return false, true, nil
	}
	if !bytes.Equal(was.body, fingerprint) {
		return true, false, k.Unlock(ctx, key, token)
	}
	if k.changes != nil {
		changes, err := k.changes(ctx, []uuid.UUID{was.message})
		if err != nil {
			return false, false, err
		}
		if t, changed := goneType(changes[was.message]); changed {
			answer := gone(t, was.message)
			return false, false, k.Store.Set(ctx, key, token, kitidem.CachedResponse{
				StatusCode: answer.status, Headers: map[string][]string{"Content-Type": {"application/problem+json"}}, Body: answer.body,
			}, Keep)
		}
	}
	api.PostingOf(ctx).Begin(key, was.message, nil)
	return false, true, nil
}

// goneType is the problem a retry gets about a message that changed.
func goneType(c Change) (api.ProblemType, bool) {
	switch c {
	case Deleted:
		return api.ProblemMessageDeleted, true
	case Edited:
		return api.ProblemMessageEdited, true
	default:
		return api.ProblemType{}, false
	}
}

// recordAsker makes the row of key, with who asked, and returns the
// message an earlier request with the key posted, if any.
func (k *Kept) recordAsker(ctx context.Context, key string, ttl time.Duration) (noted, error) {
	if k.pool == nil {
		k.memory.mu.Lock()
		defer k.memory.mu.Unlock()
		return k.memory.notes[key], nil
	}
	var person *uuid.UUID
	if p, err := identity.PrincipalFrom(ctx); err == nil {
		person = &p.UserID
	}
	var message *uuid.UUID
	var body []byte
	if err := k.pool.QueryRow(ctx, recordAsker, key, person, time.Now().Add(ttl)).Scan(&message, &body); err != nil || message == nil {
		return noted{}, err
	}
	return noted{message: *message, body: body}, nil
}

// note names the message a request with key posts, in the post's
// transaction.
func (k *Kept) note(ctx context.Context, key string, n noted) error {
	if k.pool == nil {
		k.memory.mu.Lock()
		defer k.memory.mu.Unlock()
		if k.memory.notes[key].message != (uuid.UUID{}) {
			return errPostedMeanwhile
		}
		k.memory.notes[key] = n
		return nil
	}
	tx, ok := pgxbackend.TxFromContext(ctx)
	if !ok {
		return errors.New("idempotency: a posted message is noted in its post's transaction")
	}
	tag, err := tx.Exec(ctx, notePosted, key, n.message, n.body, time.Now().Add(Keep))
	if err != nil {
		return fmt.Errorf("note the posted message: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errPostedMeanwhile
	}
	return nil
}

// errPostedMeanwhile fails a post whose key another request used
// meanwhile, a retry that overtook it, or whose person was erased.
var errPostedMeanwhile = fmt.Errorf("%w: another request with this Idempotency-Key posted the message", chat.ErrConflict)
