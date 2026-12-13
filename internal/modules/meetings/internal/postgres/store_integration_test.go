// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"bytes"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings"
	"github.com/data-insights-ai/aiyori/internal/modules/meetings/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// meetingStore is a store with Zoom set up and one feed connected at now.
func meetingStore(t *testing.T, now time.Time) (*postgres.Store, meetings.Feed) {
	t.Helper()
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), func() {}))
	app := meetings.App{Tool: meetings.ToolZoom, ClientID: "client", Sealed: []byte("sealed"), UpdatedBy: uuid.NewV7(), UpdatedAt: now}
	if err := store.PutApp(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	f := meetings.Feed{
		ID: uuid.NewV7(), ChannelID: uuid.NewV7(), Tool: meetings.ToolZoom, AccountID: uuid.NewV7(), RemoteUserID: "host-1",
		Sealed: []byte("tokens-1"), RefreshedAt: now, CreatedBy: uuid.NewV7(), CreatedAt: now,
	}
	if err := store.InsertFeed(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	return store, f
}

func pendingImport(t *testing.T, store *postgres.Store, f meetings.Feed, meeting string, now time.Time) meetings.Import {
	t.Helper()
	i := meetings.Import{
		ID: uuid.NewV7(), FeedID: f.ID, ChannelID: f.ChannelID, MeetingID: meeting, Status: meetings.ImportPending,
		NextAttemptAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	fresh, err := store.InsertImport(t.Context(), i)
	if err != nil || !fresh {
		t.Fatalf("insert %s: %v %v", meeting, fresh, err)
	}
	return i
}

// claimAll claims due imports from two workers at once until none is
// due, and counts each import's claims; each claim counts one attempt and
// fixes a message id.
func claimAll(t *testing.T, store *postgres.Store, now time.Time) map[uuid.UUID]int {
	t.Helper()
	var mu sync.Mutex
	claimed := map[uuid.UUID]int{}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			for {
				i, ok, err := store.ClaimDueImport(t.Context(), now, now.Add(time.Minute), uuid.NewV7())
				if err != nil {
					t.Error(err)
				}
				if err != nil || !ok {
					return
				}
				if i.Attempts != 1 || i.MessageID == (uuid.UUID{}) {
					t.Errorf("a claim: %+v", i)
				}
				mu.Lock()
				claimed[i.ID]++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return claimed
}

// Two workers claim each due import once.
func TestMeetingImportsAreClaimedOnce(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	store, f := meetingStore(t, now)
	const total = 20
	for n := range total {
		pendingImport(t, store, f, "inst-"+string(rune('a'+n)), now)
	}
	claimed := claimAll(t, store, now)
	if len(claimed) != total {
		t.Fatalf("%d of %d claimed", len(claimed), total)
	}
	for id, n := range claimed {
		if n != 1 {
			t.Errorf("%s claimed %d times", id, n)
		}
	}
}

// One refresh of a feed runs at a time: the second waits for the first
// and reads the tokens it stored, so a rotating refresh token is used
// once.
func TestMeetingFeedRefreshesWaitForEachOther(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	store, f := meetingStore(t, now)
	// The first refresh holds the row while the second starts; the second
	// reads the feed only once the first committed.
	var mu sync.Mutex
	var seen [][]byte
	inside, release := make(chan struct{}), make(chan struct{})
	refresh := func(hold bool) {
		_, err := store.RefreshFeed(t.Context(), f.ID, func(cur meetings.Feed) (*meetings.Feed, error) {
			mu.Lock()
			seen = append(seen, cur.Sealed)
			mu.Unlock()
			if !bytes.Equal(cur.Sealed, []byte("tokens-1")) {
				return nil, nil // renewed by the other already
			}
			if hold {
				close(inside)
				<-release
			}
			next := cur
			next.Sealed, next.RefreshedAt = []byte("tokens-2"), now.Add(time.Minute)
			return &next, nil
		})
		if err != nil {
			t.Error(err)
		}
	}
	var wg sync.WaitGroup
	wg.Go(func() { refresh(true) })
	<-inside
	wg.Go(func() { refresh(false) })
	close(release)
	wg.Wait()
	if len(seen) != 2 || !bytes.Equal(seen[0], []byte("tokens-1")) || !bytes.Equal(seen[1], []byte("tokens-2")) {
		t.Errorf("refreshes saw %q", seen)
	}
	got, _ := store.Feed(t.Context(), f.ID)
	if !bytes.Equal(got.Sealed, []byte("tokens-2")) {
		t.Errorf("after the refresh: %+v", got)
	}
}
