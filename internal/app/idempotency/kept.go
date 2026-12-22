// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package idempotency

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/data/idempotency/pgstore/v2"
	kitidem "github.com/bds421/rho-kit/data/v2/idempotency"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// Kept is the store of the kept answers: rho-kit's, and beside each the
// person who asked and the message it is about, if any (the field its
// operation's x-idempotent names). A kept answer about a message holds its
// text as it was posted, so editing the message (Edited), deleting it
// (Forget) or retention removing it (Expired) replaces the answer at once
// rather than when it expires; erasing the person (Erase) deletes every
// answer kept for them.
type Kept struct {
	kitidem.Store
	// pool records what each answer is about; nil records nothing (a
	// store in memory, in tests without a database).
	pool *pgxpool.Pool
	// memory holds the posted messages without a pool (begin).
	memory *memory
	// changes tells what became of messages since they were posted.
	changes Changes
	// expired removes rho-kit's expired keys; nil for a store that
	// expires its own.
	expired func(context.Context) (int64, error)
	// read answers the reads of replays of creates kept by their id
	// (Reads); nil answers them gone.
	read http.Handler
	// permits says whether the caller may call the read at all (Reads).
	permits Permits
}

// Change is what became of a message since an answer about it was kept.
type Change int

// The changes.
const (
	// Unchanged: the message is as it was posted.
	Unchanged Change = iota
	// Edited: someone edited the message since.
	Edited
	// Deleted: the message was deleted, retention removed it, or it was
	// never committed.
	Deleted
)

// Changes reports what became of each of the messages; one it leaves out
// is Unchanged.
type Changes func(ctx context.Context, messages []uuid.UUID) (map[uuid.UUID]Change, error)

// NewStore is rho-kit's store on the api's pool, with the messages its
// answers are about; changes tells what became of them.
func NewStore(pool *pgxpool.Pool, changes Changes) *Kept {
	store := pgstore.New(stdlib.OpenDBFromPool(pool), pgstore.WithTableName(Table))
	return &Kept{Store: store, pool: pool, changes: changes, expired: store.DeleteExpired}
}

// InMemory is a store in memory, for tests: it records which message a
// request posted (begin), not what a kept answer is about.
func InMemory() *Kept {
	return &Kept{Store: kitidem.NewMemoryStore(), memory: &memory{notes: map[string]noted{}}}
}

// aboutKey holds in a request's context the field of its answer that names
// the message the answer is about (About).
type aboutKey struct{}

func withAbout(ctx context.Context, field string) context.Context {
	return context.WithValue(ctx, aboutKey{}, field)
}

// Get is the kept answer; for a create kept by its id (readIn), what
// it created as the caller may read it now.
func (k *Kept) Get(ctx context.Context, key string, fingerprint []byte) (*kitidem.CachedResponse, bool, error) {
	kept, mismatch, err := k.Store.Get(ctx, key, fingerprint)
	if r, ok := readIn(ctx); err == nil && kept != nil && ok && kept.StatusCode/100 == 2 {
		return k.reread(ctx, r, kept), mismatch, nil
	}
	return kept, mismatch, err
}

// Set records which message the answer is about beside who asked
// (TryLock), then keeps the answer. An answer that names no message (a
// refusal) is kept without one: it holds no message's text. A key whose
// asker was erased while it was answered keeps nothing.
func (k *Kept) Set(ctx context.Context, key, token string, resp kitidem.CachedResponse, ttl time.Duration) error {
	if api.IsUnkept(ctx) {
		return k.drop(ctx, key, token)
	}
	message, ok, recorded, err := k.record(ctx, key, resp.Body, ttl)
	if err != nil || !recorded {
		return err // not recorded: erased while answered, so nothing is kept
	}
	if _, ok := readIn(ctx); ok && resp.StatusCode/100 == 2 {
		resp = idOnly(resp)
	}
	if err := k.Store.Set(ctx, key, token, resp, ttl); err != nil || !ok || k.changes == nil {
		return err
	}
	// A message edited or deleted before its answer was recorded has no
	// event left to come: its answer is replaced here. One changed later
	// finds the record (Edited, Forget, Expired).
	changes, err := k.changes(ctx, []uuid.UUID{message})
	if err != nil {
		return err
	}
	if t, changed := goneType(changes[message]); changed {
		return k.replace(ctx, gone(t, message), aKey, key)
	}
	return nil
}

// drop keeps nothing of a request whose handler marked its answer
// api.Unkept: neither the answer nor the key's lock, which holds the
// body's fingerprint, nor who asked. A retry runs again.
func (k *Kept) drop(ctx context.Context, key, token string) error {
	if k.pool != nil {
		if _, err := k.pool.Exec(ctx, fmt.Sprintf(forgetAbout, "key"), key); err != nil {
			return fmt.Errorf("forget who asked: %w", err)
		}
	}
	return k.Unlock(ctx, key, token)
}

// record notes beside key, in the row TryLock created, the message its
// answer body names, if any, with its channel, and returns the message.
// It reports false when that row is gone: the person who asked was
// erased while the request was answered, so nothing of it is kept.
func (k *Kept) record(ctx context.Context, key string, body []byte, ttl time.Duration) (uuid.UUID, bool, bool, error) {
	if k.pool == nil {
		return uuid.UUID{}, false, true, nil
	}
	field, _ := ctx.Value(aboutKey{}).(string)
	id, about := idOf(body, field)
	about = about && field != ""
	var message, channel *uuid.UUID
	if about {
		message = &id
		// Every answer about a message is a Message, whose channelId
		// names its channel (api/core.yaml).
		if c, ok := idOf(body, "channelId"); ok {
			channel = &c
		}
	}
	tag, err := k.pool.Exec(ctx, recordAbout, key, message, time.Now().Add(ttl), channel)
	if err != nil {
		return uuid.UUID{}, false, false, fmt.Errorf("record the kept answer's message: %w", err)
	}
	return id, about, tag.RowsAffected() == 1, nil
}

// TryLock takes the key's lock and records who asked (a signed route's
// request: no one) before the answer, so erasing the person while the
// request is answered finds the key too; Set keeps nothing once it did. A
// retry of a request that posted a message and was lost before its answer
// was kept gets that message (begin).
func (k *Kept) TryLock(ctx context.Context, key string, fingerprint []byte, ttl time.Duration) (string, bool, bool, error) {
	token, mismatch, ok, err := k.Store.TryLock(ctx, key, fingerprint, ttl)
	if err != nil || !ok {
		return token, mismatch, ok, err
	}
	mismatch, ok, err = k.begin(ctx, key, token, fingerprint, ttl)
	if err != nil {
		return "", false, false, errors.Join(err, k.Unlock(ctx, key, token))
	}
	if !ok {
		token = ""
	}
	return token, mismatch, ok, nil
}

// idOf is the uuid in the answer's field.
func idOf(body []byte, field string) (uuid.UUID, bool) {
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil {
		return uuid.UUID{}, false
	}
	s, _ := fields[field].(string)
	id, err := uuid.Parse(s)
	return id, err == nil
}

const (
	// recordAsker is the row of a key whose lock is taken: who asked, and
	// the message an earlier request with the key posted (notePosted),
	// until it expires.
	recordAsker = `INSERT INTO idempotency.kept_messages AS k (key, person, expires_at) VALUES ($1, $2, $3)
ON CONFLICT (key) DO UPDATE SET person = EXCLUDED.person, channel_id = NULL,
  message_id = CASE WHEN k.posted_body IS NOT NULL AND k.expires_at > now() THEN k.message_id END,
  posted_body = CASE WHEN k.message_id IS NOT NULL AND k.expires_at > now() THEN k.posted_body END,
  expires_at = CASE WHEN k.message_id IS NOT NULL AND k.posted_body IS NOT NULL AND k.expires_at > now() THEN k.expires_at ELSE EXCLUDED.expires_at END
RETURNING message_id, posted_body`
	// notePosted names the message of a post in its transaction, once.
	notePosted = `UPDATE idempotency.kept_messages SET message_id = $2, posted_body = $3, expires_at = $4
WHERE key = $1 AND message_id IS NULL`
	// recordAbout adds what the answer is about to the row recordAsker
	// made; once erasure deleted it, it matches nothing.
	recordAbout = `UPDATE idempotency.kept_messages SET message_id = $2, expires_at = $3, channel_id = $4 WHERE key = $1`
	// replaced puts a text-free problem in place of a kept answer.
	replaced = `UPDATE idempotency.idempotency_keys SET status_code = $2, headers = $3, response_body = $4`
	aKey     = ` WHERE key = $1`
	about    = ` WHERE key IN (SELECT key FROM idempotency.kept_messages WHERE message_id = $1)`
	// aboutUndeleted leaves an answer that already says the message was
	// deleted: an edit after the deletion changes nothing.
	aboutUndeleted = about + ` AND status_code <> 410`
	// inChannel are the messages of a channel whose kept answers do not
	// say yet that the message was deleted.
	inChannel = `SELECT DISTINCT a.message_id::text FROM idempotency.kept_messages a
JOIN idempotency.idempotency_keys k ON k.key = a.key
WHERE a.channel_id = $1 AND convert_from(k.response_body, 'UTF8') NOT LIKE '%#message-deleted"%'`
	forgetKeys   = `DELETE FROM idempotency.idempotency_keys WHERE key IN (SELECT key FROM idempotency.kept_messages WHERE person = $1)`
	forgetAbout  = `DELETE FROM idempotency.kept_messages WHERE %s = $1`
	expiredAbout = `DELETE FROM idempotency.kept_messages WHERE expires_at <= now()`
)

// problemHeaders are the headers of a kept answer a change replaced.
const problemHeaders = `{"Content-Type":["application/problem+json"]}`

// goneProblem is the 410 a key keeps once the message its first request
// posted is edited or deleted: the message's id, which tells the client
// that the message was posted, and no text and no instance, as the
// request it answers is a later one.
type goneProblem struct {
	api.Problem
	MessageID uuid.UUID `json:"messageId"`
}

// kept is a problem a key keeps in place of its first answer.
type kept struct {
	status int
	body   []byte
}

func gone(t api.ProblemType, message uuid.UUID) kept {
	detail := "the message this key posted was deleted"
	if t == api.ProblemMessageEdited {
		detail = "the message this key posted was edited since"
	}
	body, err := json.Marshal(goneProblem{Problem: t.Problem(context.Background(), detail), MessageID: message})
	if err != nil {
		panic(err)
	}
	return kept{status: t.Status, body: body}
}

// replace puts answer in place of the kept answers where selects, by arg.
func (k *Kept) replace(ctx context.Context, answer kept, where string, arg any) error {
	_, err := k.pool.Exec(ctx, replaced+where, arg, answer.status, problemHeaders, answer.body)
	return err
}

// Forget replaces the kept answers about a deleted message with its 410
// (api.ProblemMessageDeleted): a retry learns that its message was posted
// and is gone, gets no text, and posts nothing again. The record of the
// message stays, so that erasing the person who posted it still finds and
// deletes the key; the sweep removes it when it expires.
func (k *Kept) Forget(ctx context.Context, message uuid.UUID) error {
	if k.pool == nil {
		return nil
	}
	return k.replace(ctx, gone(api.ProblemMessageDeleted, message), about, message)
}

// Edited replaces the kept answers about an edited message with its 410
// (api.ProblemMessageEdited): a retry learns that its message was posted,
// gets none of the text it had then, and posts nothing again.
func (k *Kept) Edited(ctx context.Context, message uuid.UUID) error {
	if k.pool == nil {
		return nil
	}
	return k.replace(ctx, gone(api.ProblemMessageEdited, message), aboutUndeleted, message)
}

// expiredBatch is how many messages Expired asks chat about at once.
const expiredBatch = 300

// Expired replaces with the 410 the kept answers about the messages of
// channel that retention removed: its event names only the channel.
func (k *Kept) Expired(ctx context.Context, channel uuid.UUID) error {
	if k.pool == nil || k.changes == nil {
		return nil
	}
	rows, err := k.pool.Query(ctx, inChannel, channel)
	if err != nil {
		return fmt.Errorf("the kept answers' messages: %w", err)
	}
	held, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("the kept answers' messages: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(held))
	for _, s := range held {
		id, err := uuid.Parse(s)
		if err != nil {
			return fmt.Errorf("a kept answer's message: %w", err)
		}
		ids = append(ids, id)
	}
	for batch := range slices.Chunk(ids, expiredBatch) {
		changes, err := k.changes(ctx, batch)
		if err != nil {
			return err
		}
		for _, id := range batch {
			if changes[id] != Deleted {
				continue
			}
			if err := k.replace(ctx, gone(api.ProblemMessageDeleted, id), about, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// Erase deletes the kept answers a person asked for, through a session or
// any of their keys.
func (k *Kept) Erase(ctx context.Context, person uuid.UUID) error {
	if k.pool == nil {
		return nil
	}
	return pgx.BeginFunc(ctx, k.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, forgetKeys, person); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, fmt.Sprintf(forgetAbout, "person"), person)
		return err
	})
}

// DeleteExpired removes the expired keys and what they were about.
func (k *Kept) DeleteExpired(ctx context.Context) (int64, error) {
	if k.expired == nil {
		return 0, nil
	}
	n, err := k.expired(ctx)
	if k.pool != nil {
		_, aboutErr := k.pool.Exec(ctx, expiredAbout)
		err = errors.Join(err, aboutErr)
	}
	return n, err
}

// Personal is the kept answers' part of a person's data: the export has
// nothing of them (the messages are exported where they are kept), and
// the erasure deletes the answers the person asked for.
func (k *Kept) Personal() module.PersonalPart {
	return module.PersonalPart{
		Module: "idempotency",
		Stage:  module.StageData,
		Export: func(context.Context, uuid.UUID) (func(module.ExportWriter), error) {
			return func(module.ExportWriter) {}, nil
		},
		Erase: func(ctx context.Context, e module.Erasure) error { return k.Erase(ctx, e.Person) },
	}
}
