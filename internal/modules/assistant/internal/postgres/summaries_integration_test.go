// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat/records"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres/gen"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/summaries"
)

var summarized = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

// summaryStores are the api's and the work role's summaries on one
// database, and the assistants' store, whose assistants they belong to.
type summaryStores struct {
	api, work *postgres.Summaries
	store     *postgres.Store
	// held are the messages chat answers that a legal hold keeps; with
	// waits set, chat answers once the test releases raceLock.
	held  *[]uuid.UUID
	waits *bool
	pool  *pgxbackend.Pool
}

func newSummaryStores(t *testing.T) summaryStores {
	t.Helper()
	pool, name := testdb.New(t)
	held, waits := &[]uuid.UUID{}, new(bool)
	among := func(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
		if *waits {
			if _, err := pool.Querier(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, raceLock); err != nil {
				return nil, err
			}
		}
		return slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return !slices.Contains(*held, id) }), nil
	}
	work := postgres.NewSummaries(testdb.Pool(t, name, "aiyori_work"), nil)
	return summaryStores{postgres.NewSummaries(pool, among), work, postgres.NewStore(pool), held, waits, pool}
}

// summaryOf is a summary of a new assistant.
func (st summaryStores) summaryOf(t *testing.T, person, through uuid.UUID) summaries.Summary {
	t.Helper()
	id := uuid.NewV7()
	settings := assistant.Settings{AssistantID: id, Provider: "anthropic", Model: "claude-sonnet-5-5", UpdatedAt: summarized, Version: 1}
	err := st.store.InsertSettings(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	return summaries.Summary{
		AssistantID: id, ChannelID: uuid.NewV7(), PersonID: person,
		Text: "The locker code is 4711.", Through: through, Messages: []uuid.UUID{through}, OldestAt: summarized, UpdatedAt: summarized,
	}
}

// The work role stores a summary once and extends it only from the one it
// extends; the api reads a person's.
func TestSummariesAreExtendedAgainstPostgreSQL(t *testing.T) {
	st := newSummaryStores(t)
	api, work := st.api, st.work
	ctx := t.Context()
	person, first, second := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	s := st.summaryOf(t, person, first)
	if saved, err := work.SaveSummary(ctx, s, uuid.UUID{}); !saved || err != nil {
		t.Fatal(saved, err)
	}
	if saved, err := work.SaveSummary(ctx, s, uuid.UUID{}); saved || err != nil {
		t.Errorf("a second first summary: %v, %v", saved, err)
	}
	extended := s
	extended.Text, extended.Through, extended.Messages = "4711, and lunch at noon.", second, []uuid.UUID{first, second}
	if saved, err := work.SaveSummary(ctx, extended, uuid.NewV7()); saved || err != nil {
		t.Errorf("extended from another: %v, %v", saved, err)
	}
	if saved, err := work.SaveSummary(ctx, extended, first); !saved || err != nil {
		t.Fatal(saved, err)
	}
	got, found, err := work.Summary(ctx, s.SummaryKey)
	if err != nil || !found || got.Text != extended.Text || len(got.Messages) != 2 || got.PersonID != person || !got.OldestAt.Equal(summarized) {
		t.Errorf("summary %+v, %v", got, err)
	}
	if mine, err := api.PersonSummaries(ctx, person, uuid.UUID{}); err != nil || len(mine) != 1 || mine[0].Text != extended.Text {
		t.Errorf("person's %+v, %v", mine, err)
	}
}

// The api drops a summary on a deletion of a message it covers, by
// retention past its oldest message (a held channel's kept) and with its
// person.
func TestSummariesAreDroppedAgainstPostgreSQL(t *testing.T) {
	st := newSummaryStores(t)
	api, work := st.api, st.work
	ctx := t.Context()
	person := uuid.NewV7()
	deleted, kept, held := st.summaryOf(t, person, uuid.NewV7()), st.summaryOf(t, person, uuid.NewV7()), st.summaryOf(t, uuid.NewV7(), uuid.NewV7())
	for _, s := range []summaries.Summary{deleted, kept, held} {
		if _, err := work.SaveSummary(ctx, s, uuid.UUID{}); err != nil {
			t.Fatal(err)
		}
	}
	*st.held = []uuid.UUID{deleted.Through}
	if n, err := api.ForgetMessage(ctx, deleted.Through); n != 0 || err != nil {
		t.Errorf("forgot %d held, %v", n, err)
	}
	*st.held = nil
	if n, err := api.ForgetMessage(ctx, deleted.Through); n != 1 || err != nil {
		t.Errorf("forgot %d, %v", n, err)
	}
	if n, err := api.ExpireSummaries(ctx, records.Expiry{Before: summarized}); n != 0 || err != nil {
		t.Errorf("expired %d at their oldest, %v", n, err)
	}
	// A summary that folds a message a legal hold keeps stays through
	// retention and its person's erasure until the hold goes.
	*st.held = held.Messages
	if n, err := api.ExpireSummaries(ctx, records.Expiry{Before: summarized.Add(time.Hour)}); n != 1 || err != nil {
		t.Errorf("expired %d, %v; want the one no hold keeps", n, err)
	}
	if n, err := api.DeletePersonSummaries(ctx, held.PersonID, held.ChannelID); n != 0 || err != nil {
		t.Errorf("deleted %d held, %v", n, err)
	}
	*st.held = nil
	if n, err := api.DeletePersonSummaries(ctx, held.PersonID, held.ChannelID); n != 1 || err != nil {
		t.Errorf("deleted %d, %v", n, err)
	}
	if _, err := work.ExpireSummaries(ctx, records.Expiry{Before: summarized.Add(time.Hour)}); err == nil {
		t.Error("a removal without an answer on holds went ahead")
	}
	if _, found, _ := work.Summary(ctx, kept.SummaryKey); found {
		t.Error("an expired summary stays")
	}
}

// The work role drops a summary whose folded messages changed, and a
// summary goes with its assistant.
func TestSummariesGoWithTheirAssistantAgainstPostgreSQL(t *testing.T) {
	st := newSummaryStores(t)
	ctx := t.Context()
	dropped, kept := st.summaryOf(t, uuid.UUID{}, uuid.NewV7()), st.summaryOf(t, uuid.UUID{}, uuid.NewV7())
	for _, s := range []summaries.Summary{dropped, kept} {
		if _, err := st.work.SaveSummary(ctx, s, uuid.UUID{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.work.DropSummary(ctx, dropped.SummaryKey); err != nil {
		t.Fatal(err)
	}
	if err := st.store.DeleteSettings(ctx, kept.AssistantID); err != nil {
		t.Fatal(err)
	}
	for _, s := range []summaries.Summary{dropped, kept} {
		if _, found, err := st.work.Summary(ctx, s.SummaryKey); found || err != nil {
			t.Errorf("summary of %v stays: %v", s.AssistantID, err)
		}
	}
}

// raceLock is the advisory lock a test holds while a removal asks chat
// about holds, so a summary written then lands in between.
const raceLock = 4711

// A summary written while the retention asks chat about holds, folding a
// message chat was not asked about, stays for the next removal.
func TestASummaryWrittenWhileTheHoldsAreCheckedStays(t *testing.T) {
	st := newSummaryStores(t)
	ctx := t.Context()
	old := st.summaryOf(t, uuid.NewV7(), uuid.NewV7())
	if _, err := st.work.SaveSummary(ctx, old, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	*st.waits = true
	blocking, err := st.pool.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := blocking.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, raceLock); err != nil {
		t.Fatal(err)
	}
	type result struct {
		n   int
		err error
	}
	done := make(chan result, 1)
	go func() {
		n, err := st.api.ExpireSummaries(ctx, records.Expiry{Before: summarized.Add(time.Hour)})
		done <- result{n, err}
	}()
	testdb.AwaitLockWait(t, st.pool, 1)
	late := st.summaryOf(t, uuid.NewV7(), uuid.NewV7())
	if _, err := st.work.SaveSummary(ctx, late, uuid.UUID{}); err != nil {
		t.Fatal(err)
	}
	if err := blocking.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.err != nil || r.n != 1 {
		t.Fatalf("expired %d, %v; want only the checked summary", r.n, r.err)
	}
	if _, found, _ := st.work.Summary(ctx, late.SummaryKey); !found {
		t.Error("the summary written in between went")
	}
}

// The query itself forgets a summary no hold keeps whether keep comes as
// NULL or empty: a nil list never keeps every summary (over-retention).
func TestForgettingTakesANilOrEmptyKeep(t *testing.T) {
	st := newSummaryStores(t)
	q := gen.New(st.pool.Pool())
	for name, keep := range map[string][]uuid.UUID{"nil": nil, "empty": {}} {
		s := st.summaryOf(t, uuid.NewV7(), uuid.NewV7())
		if _, err := st.work.SaveSummary(t.Context(), s, uuid.UUID{}); err != nil {
			t.Fatal(err)
		}
		n, err := q.ForgetSummaryMessage(t.Context(), gen.ForgetSummaryMessageParams{MessageID: s.Through, Keep: keep, Checked: s.Messages})
		if err != nil || n != 1 {
			t.Errorf("%s keep forgot %d, %v", name, n, err)
		}
	}
}
