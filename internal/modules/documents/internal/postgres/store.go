// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package postgres stores the documents module's data in its PostgreSQL
// schema "documents", through the queries sqlc generates into gen.
package postgres

import (
	"context"
	"embed"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"time"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/safecast"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/data-insights-ai/aiyori/internal/modules/documents"
	"github.com/data-insights-ai/aiyori/internal/modules/documents/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

//go:embed rights.txt rights-work.txt
var rightsFiles embed.FS

// Rights holds what the api's and the work role's logins may do in the schema
// (module.Schema.Rights).
func Rights() fs.FS { return rightsFiles }

// Migrations returns the module's migrations for the migrate role.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic("documents/postgres: " + err.Error()) // only a wrong literal above
	}
	return sub
}

// Store implements documents.Store. Events go into the outbox in the same
// transaction, so a rolled-back change sends nothing.
type Store struct {
	pool   *pgxbackend.Pool
	events *outbox.Writer
}

// NewStore returns a store on pool that writes events through events.
func NewStore(pool *pgxbackend.Pool, events *outbox.Writer) *Store {
	return &Store{pool: pool, events: events}
}

var _ documents.Store = (*Store)(nil)

// q is the queries on ctx's transaction, else on the pool.
func (s *Store) q(ctx context.Context) *gen.Queries { return gen.New(s.pool.Querier(ctx)) }

// tx is q for what only a transaction may do.
func (s *Store) tx(ctx context.Context, what string) (*gen.Queries, error) {
	if _, ok := pgxbackend.TxFromContext(ctx); !ok {
		return nil, errors.New("documents/postgres: " + what + " outside InTx")
	}
	return s.q(ctx), nil
}

// InTx implements documents.Store: fn runs in a transaction carried by its
// ctx, or in a savepoint of the caller's.
func (s *Store) InTx(ctx context.Context, fn func(context.Context, documents.Store) error) error {
	return s.pool.InTx(ctx, func(ctx context.Context) error { return fn(ctx, s) })
}

// Emit implements documents.Store.
func (s *Store) Emit(ctx context.Context, e documents.Event) error {
	if _, err := s.tx(ctx, "Emit"); err != nil {
		return err
	}
	payload, err := e.Payload()
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	if err := s.events.Write(ctx, outbox.Live(e.Topic(), e.Type(), payload)); err != nil {
		return fmt.Errorf("write event: %w", err)
	}
	return nil
}

// Insert implements documents.Store.
func (s *Store) Insert(ctx context.Context, d documents.Document, state documents.State, limit int) error {
	q, err := s.tx(ctx, "Insert")
	if err != nil {
		return err
	}
	if err := q.LockConversation(ctx, d.ChannelID); err != nil {
		return err
	}
	n, err := q.InsertDocument(ctx, gen.InsertDocumentParams{
		ID: d.ID, ChannelID: d.ChannelID, MessageID: d.MessageID, Title: d.Title, Version: safecast.IntToInt32(d.Version),
		TreeSchema: safecast.IntToInt32(state.Schema), Tree: string(state.Tree), CreatedBy: idPtr(d.CreatedBy), UpdatedBy: idPtr(d.UpdatedBy),
		CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt, DocumentLimit: int64(limit),
	})
	if err == nil && n == 0 {
		return fmt.Errorf("%w: the conversation has %d documents, the most it may have", documents.ErrConflict, limit)
	}
	return err
}

// Document implements documents.Store.
func (s *Store) Document(ctx context.Context, id uuid.UUID) (documents.Document, error) {
	row, err := s.q(ctx).Document(ctx, id)
	return documentOf(row), mapErr(err)
}

// State implements documents.Store.
func (s *Store) State(ctx context.Context, id uuid.UUID) (documents.Document, documents.State, error) {
	r, err := s.q(ctx).DocumentState(ctx, id)
	if err != nil {
		return documents.Document{}, documents.State{}, mapErr(err)
	}
	d := documentOf(gen.DocumentRow{
		ID: r.ID, ChannelID: r.ChannelID, MessageID: r.MessageID, Title: r.Title, Version: r.Version,
		CreatedBy: r.CreatedBy, UpdatedBy: r.UpdatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		ChannelDocument: r.ChannelDocument,
	})
	return d, documents.State{Schema: int(r.TreeSchema), Tree: jsontext.Value(r.Tree)}, nil
}

// ByMessage implements documents.Store.
func (s *Store) ByMessage(ctx context.Context, messageID uuid.UUID) (bool, error) {
	return s.q(ctx).HasMessage(ctx, messageID)
}

// Of implements documents.Store.
func (s *Store) Of(ctx context.Context, channelID, before uuid.UUID, limit int) ([]documents.Document, error) {
	rows, err := s.q(ctx).DocumentsOf(ctx, gen.DocumentsOfParams{ChannelID: channelID, Before: idPtr(before), RowLimit: safecast.IntToInt32(limit)})
	out := make([]documents.Document, len(rows))
	for i, r := range rows {
		out[i] = documentOf(gen.DocumentRow(r))
	}
	return out, err
}

// ChannelDocument implements documents.Store.
func (s *Store) ChannelDocument(ctx context.Context, channelID uuid.UUID) (documents.Document, error) {
	row, err := s.q(ctx).ChannelDocument(ctx, channelID)
	return documentOf(gen.DocumentRow(row)), mapErr(err)
}

// SetChannelDocument implements documents.Store.
func (s *Store) SetChannelDocument(ctx context.Context, channelID, id uuid.UUID, at time.Time) (documents.Document, error) {
	q, err := s.tx(ctx, "SetChannelDocument")
	if err != nil {
		return documents.Document{}, err
	}
	// Two at once would each see the other's place still taken.
	if err := q.LockConversation(ctx, channelID); err != nil {
		return documents.Document{}, err
	}
	if err := q.ReplaceChannelDocument(ctx, gen.ReplaceChannelDocumentParams{ChannelID: channelID, ID: id, Until: at}); err != nil {
		return documents.Document{}, err
	}
	row, err := q.SetChannelDocument(ctx, gen.SetChannelDocumentParams{ID: id, ChannelID: channelID})
	return documentOf(gen.DocumentRow(row)), mapErr(err)
}

// SetMessage implements documents.Store.
func (s *Store) SetMessage(ctx context.Context, id, messageID uuid.UUID) (documents.Document, error) {
	q, err := s.tx(ctx, "SetMessage")
	if err != nil {
		return documents.Document{}, err
	}
	row, err := q.SetMessage(ctx, gen.SetMessageParams{ID: id, MessageID: messageID})
	return documentOf(gen.DocumentRow(row)), mapErr(err)
}

// Rename implements documents.Store.
func (s *Store) Rename(ctx context.Context, id uuid.UUID, title string, by uuid.UUID, at time.Time) (documents.Document, error) {
	row, err := s.q(ctx).RenameDocument(ctx, gen.RenameDocumentParams{ID: id, Title: title, UpdatedBy: idPtr(by), UpdatedAt: at})
	return documentOf(gen.DocumentRow(row)), mapErr(err)
}

// Lock implements documents.Store.
func (s *Store) Lock(ctx context.Context, id uuid.UUID) error {
	q, err := s.tx(ctx, "Lock")
	if err != nil {
		return err
	}
	_, err = q.LockDocument(ctx, id)
	return mapErr(err)
}

// Delete implements documents.Store.
func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	q, err := s.tx(ctx, "Delete")
	if err != nil {
		return err
	}
	n, err := q.DeleteDocument(ctx, id)
	if err == nil && n == 0 {
		return documents.ErrNotFound
	}
	return err
}

// Append implements documents.Store.
func (s *Store) Append(ctx context.Context, c documents.Commit, state documents.State) (bool, error) {
	q, err := s.tx(ctx, "Append")
	if err != nil {
		return false, err
	}
	n, err := q.AdvanceDocument(ctx, gen.AdvanceDocumentParams{
		ID: c.DocumentID, Version: safecast.IntToInt32(c.Version), TreeSchema: safecast.IntToInt32(state.Schema), Tree: string(state.Tree),
		UpdatedBy: idPtr(c.By), UpdatedAt: c.At, Ref: c.Ref, Bytes: int64(len(c.Steps)),
	})
	if err != nil || n == 0 {
		return false, err
	}
	return true, q.InsertCommit(ctx, gen.InsertCommitParams{
		DocumentID: c.DocumentID, Version: safecast.IntToInt32(c.Version), Ref: c.Ref, Steps: string(c.Steps), SentBy: idPtr(c.By), SentAt: c.At,
		WorkflowID: idPtr(c.Cause.WorkflowID),
		RunDepth:   pgtype.Int4{Int32: safecast.IntToInt32(c.Cause.RunDepth), Valid: c.Cause.WorkflowID != uuid.UUID{}},
	})
}

// CommitByRef implements documents.Store.
func (s *Store) CommitByRef(ctx context.Context, id, ref uuid.UUID) (documents.Commit, error) {
	row, err := s.q(ctx).CommitByRef(ctx, gen.CommitByRefParams{DocumentID: id, Ref: ref})
	return commitOf(row), mapErr(err)
}

// Commits implements documents.Store.
func (s *Store) Commits(ctx context.Context, id uuid.UUID, after, limit, bytes int) ([]documents.Commit, error) {
	rows, err := s.q(ctx).CommitsAfter(ctx, gen.CommitsAfterParams{
		DocumentID: id, After: safecast.IntToInt32(after), RowLimit: safecast.IntToInt32(limit), MaxBytes: int64(bytes),
	})
	// Retention removes the oldest: a list that starts later has a gap.
	if err != nil || len(rows) == 0 || int(rows[0].Version) != after+1 {
		return nil, err
	}
	return commitsOf(rows), nil
}

// Policy implements documents.Store.
func (s *Store) Policy(ctx context.Context) (documents.Policy, error) {
	rows, err := s.q(ctx).Policy(ctx)
	if err != nil || len(rows) == 0 {
		return documents.DefaultPolicy(), err
	}
	r := rows[0]
	return documents.Policy{
		Version: int(r.Version), Creators: documents.Creators(r.Creators),
		Limits: documents.Limits{
			PerConversation: int(r.PerConversation), Blocks: int(r.Blocks), StateBytes: int(r.StateBytes), CommitBytes: int(r.CommitBytes),
		},
		UpdatedBy: idOf(r.UpdatedBy), UpdatedAt: r.UpdatedAt,
	}, nil
}

// SetPolicy implements documents.Store.
func (s *Store) SetPolicy(ctx context.Context, p documents.Policy, from int) error {
	in := gen.InsertPolicyParams{
		Version: safecast.IntToInt32(p.Version), Creators: string(p.Creators), PerConversation: safecast.IntToInt32(p.Limits.PerConversation),
		Blocks: safecast.IntToInt32(p.Limits.Blocks), StateBytes: safecast.IntToInt32(p.Limits.StateBytes),
		CommitBytes: safecast.IntToInt32(p.Limits.CommitBytes), UpdatedBy: idPtr(p.UpdatedBy), UpdatedAt: p.UpdatedAt,
	}
	var n int64
	var err error
	if from == 0 {
		n, err = s.q(ctx).InsertPolicy(ctx, in)
	} else {
		n, err = s.q(ctx).UpdatePolicy(ctx, gen.UpdatePolicyParams{
			Version: in.Version, Creators: in.Creators, PerConversation: in.PerConversation, Blocks: in.Blocks, StateBytes: in.StateBytes,
			CommitBytes: in.CommitBytes, UpdatedBy: in.UpdatedBy, UpdatedAt: in.UpdatedAt, FromVersion: safecast.IntToInt32(from),
		})
	}
	if err == nil && n == 0 {
		return documents.ErrStale
	}
	return err
}

// CreatedBy implements documents.Store.
func (s *Store) CreatedBy(ctx context.Context, person uuid.UUID) ([]documents.Document, error) {
	rows, err := s.q(ctx).DocumentsCreatedBy(ctx, person)
	out := make([]documents.Document, len(rows))
	for i, r := range rows {
		out[i] = documentOf(gen.DocumentRow(r))
	}
	return out, err
}

// CommitsBy implements documents.Store.
func (s *Store) CommitsBy(ctx context.Context, person uuid.UUID, after documents.Commit, limit int) ([]documents.Commit, error) {
	rows, err := s.q(ctx).CommitsBy(ctx, gen.CommitsByParams{
		Person: person, AfterDocument: after.DocumentID, AfterVersion: safecast.IntToInt32(after.Version), RowLimit: safecast.IntToInt32(limit),
	})
	return commitsOf(rows), err
}

func documentOf(r gen.DocumentRow) documents.Document {
	return documents.Document{
		ID: r.ID, ChannelID: r.ChannelID, MessageID: r.MessageID, Title: r.Title, Version: int(r.Version),
		CreatedBy: idOf(r.CreatedBy), UpdatedBy: idOf(r.UpdatedBy), CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		ChannelDocument: r.ChannelDocument,
	}
}

func commitOf(r gen.DocumentsCommit) documents.Commit {
	return documents.Commit{
		DocumentID: r.DocumentID, Version: int(r.Version), Ref: r.Ref, Steps: jsontext.Value(r.Steps), By: idOf(r.SentBy), At: r.SentAt,
		Cause: causeOf(r.WorkflowID, r.RunDepth),
	}
}

func causeOf(workflowID *uuid.UUID, depth pgtype.Int4) documents.Cause {
	return documents.Cause{WorkflowID: idOf(workflowID), RunDepth: int(depth.Int32)}
}

func commitsOf(rows []gen.DocumentsCommit) []documents.Commit {
	out := make([]documents.Commit, len(rows))
	for i, r := range rows {
		out[i] = commitOf(r)
	}
	return out
}

func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return documents.ErrNotFound
	}
	return err
}

// idPtr and idOf map the zero UUID to NULL and back.
func idPtr(id uuid.UUID) *uuid.UUID {
	if id == (uuid.UUID{}) {
		return nil
	}
	return &id
}

func idOf(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.UUID{}
	}
	return *id
}
