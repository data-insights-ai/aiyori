// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package outboxtest keeps what an outbox.Writer writes in memory, for
// the unit tests of what writes through one.
package outboxtest

import (
	"context"
	"slices"
	"sync"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// Entries keeps the entries written, in their order.
type Entries struct {
	mu   sync.Mutex
	list []rhooutbox.Entry
}

// Insert implements rho-kit's outbox.Inserter.
func (e *Entries) Insert(_ context.Context, entry rhooutbox.Entry) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.list = append(e.list, entry)
	return nil
}

// All are the entries written so far.
func (e *Entries) All() []rhooutbox.Entry {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.list)
}

// Writer is a writer into new Entries; wake runs as the relay's would
// (nil: nothing).
func Writer(wake func()) (*outbox.Writer, *Entries) {
	entries := &Entries{}
	return outbox.NewWriter(entries, wake), entries
}

// InTx is ctx as a transaction's, which Writer.Write requires, for a test
// without a database. Nothing commits, so nothing wakes.
func InTx(ctx context.Context) context.Context { return pgxbackend.WithTx(ctx, noTx{}) }

// noTx stands for a transaction nobody queries.
type noTx struct{ pgx.Tx }

// Discard is a writer whose entries nobody reads.
func Discard() *outbox.Writer {
	w, _ := Writer(nil)
	return w
}
