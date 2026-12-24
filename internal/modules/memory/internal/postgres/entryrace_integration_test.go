// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/memory"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/internal/record"
	"github.com/data-insights-ai/aiyori/internal/modules/memory/memorytest"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// stalled is a store whose proposal stalls after it inserted its entry,
// the transaction still open, until release closes.
type stalled struct {
	memory.Store
	inserted, release chan struct{}
}

func (s stalled) InTx(ctx context.Context, fn func(context.Context, memory.Store) error) error {
	return s.Store.InTx(ctx, func(ctx context.Context, tx memory.Store) error {
		return fn(ctx, stalled{tx, s.inserted, s.release})
	})
}

func (s stalled) InsertEntry(ctx context.Context, e memory.Entry) error {
	if err := s.Store.InsertEntry(ctx, e); err != nil {
		return err
	}
	close(s.inserted)
	<-s.release
	return nil
}

// Two proposals of one fixed id overlap (two jobs of one workflow run at
// its record step, two deliveries of one closed poll): the second waits
// on the first's commit, is refused by the primary key, tries again and
// finds the entry. Both get it, without an error, and it is stored once.
func TestTwoProposalsOfOneIDStoreOneEntry(t *testing.T) {
	pool, _ := testdb.New(t)
	h := memorytest.NewHarness(t)
	ada, adaID := h.Person()
	general := h.Channel(ada, "general")
	said := h.Post(ada, general.ID, "We ship on Friday.")
	plain := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	slow := stalled{plain, make(chan struct{}), make(chan struct{})}
	on := func(store memory.Store) *record.Service {
		return memorytest.PartsOf(memory.NewService(store, h.ChatParts, h.Accounts, h.Reminders,
			memory.WithClock(func() time.Time { return h.Now }), memory.WithHolds(h.Records))).Record
	}
	in := memory.Proposal{ChannelID: general.ID, WorkflowRunID: uuid.NewV7(), Entries: []memory.NewEntry{{
		ID: uuid.NewV7(), Kind: memory.KindActionItem, Text: "Ship it", MessageID: said.ID, OwnerID: adaID, DueAt: h.Now.Add(time.Hour),
	}}}
	var wg sync.WaitGroup
	release := sync.OnceFunc(func() { close(slow.release) })
	t.Cleanup(func() { release(); wg.Wait() }) // also when the test stops early
	propose := func(s *record.Service) {
		wg.Go(func() {
			got, err := s.Propose(ada, in)
			if err != nil || len(got) != 1 || got[0].ID != in.Entries[0].ID {
				t.Errorf("propose: %+v, %v; want the entry", got, err)
			}
		})
	}
	propose(on(slow))
	<-slow.inserted
	propose(on(plain))
	testdb.AwaitLockWait(t, pool, 1)
	release()
	wg.Wait()
	page, err := on(plain).Entries(ada, general.ID, memory.Filter{}, uuid.UUID{}, 0)
	if err != nil || len(page.Items) != 1 {
		t.Errorf("entries %+v, %v; want one", page.Items, err)
	}
}
