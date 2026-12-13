// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package search_test

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/data-insights-ai/aiyori/internal/chat/chattest"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// slowSearch is a store whose searches run until open is closed.
type slowSearch struct {
	*chattest.Store
	open    chan struct{}
	running atomic.Int32
}

func (s *slowSearch) Search(ctx context.Context, p search.SearchParams) ([]search.SearchHit, error) {
	s.running.Add(1)
	<-s.open
	return s.Store.Search(ctx, p)
}

// A second search of the same account waits for the first, while another
// account's runs; one that waits ends with its context.
func TestASecondSearchOfTheSameAccountWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		store := &slowSearch{Store: h.Store, open: make(chan struct{})}
		h.service.Service = search.New(h.Service, store, search.WithMaxSearches(2))
		ada, _ := h.Member()
		bob, _ := h.Member()
		done := make(chan error, 3)
		search := func(ctx context.Context) {
			_, err := h.service.Search(ctx, "release", search.Newest, "", 0)
			done <- err
		}
		go search(ada)
		synctest.Wait()
		go search(ada)
		synctest.Wait()
		if n := store.running.Load(); n != 1 {
			t.Fatalf("%d searches run, want only Ada's first", n)
		}
		go search(bob)
		synctest.Wait()
		if n := store.running.Load(); n != 2 {
			t.Fatalf("%d searches run, want Bob's beside Ada's first", n)
		}
		waiting, cancel := context.WithCancel(ada)
		go search(waiting)
		synctest.Wait()
		cancel()
		if err := <-done; err == nil {
			t.Error("a search that waited until its context ended succeeded")
		}
		close(store.open)
		for range 3 {
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
		if n := store.running.Load(); n != 3 {
			t.Errorf("%d searches ran, want 3: the one that gave up never ran", n)
		}
	})
}
