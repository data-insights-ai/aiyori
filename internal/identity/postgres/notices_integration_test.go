// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/notices"
)

// Two workers that hear the same events send each notice once: the first
// claims the person's notices for its transaction while it sends them,
// and the second, which runs meanwhile, skips them instead of sending
// them again.
func TestTwoWorkersNeverSendANoticeTwice(t *testing.T) {
	_, store, service, ada, _ := oneAdmin(t)
	ctx := context.Background()
	var want []uuid.UUID
	for i, kind := range []identity.NoticeKind{identity.NoticePasskeyAdded, identity.NoticeAPIKeyCreated, identity.NoticeSignOnLinked} {
		n := identity.Notice{ID: uuid.NewV7(), UserID: ada.User.ID, Kind: kind, Name: "x", CreatedAt: time.Now().Add(time.Duration(i) * time.Second)}
		if err := store.InsertNotice(ctx, n); err != nil {
			t.Fatal(err)
		}
		want = append(want, n.ID)
	}
	part := notices.New(service, store)
	var mu sync.Mutex
	sent := map[uuid.UUID]int{}
	record := func(_ context.Context, n identity.Notice) error {
		mu.Lock()
		defer mu.Unlock()
		sent[n.ID]++
		return nil
	}
	holding, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	slow := func(ctx context.Context, n identity.Notice) error {
		once.Do(func() {
			close(holding)
			<-release
		})
		return record(ctx, n)
	}
	first := make(chan error)
	go func() { first <- part.Send(ctx, ada.User.ID, slow, 5) }()
	<-holding
	if err := part.Send(ctx, ada.User.ID, record, 5); err != nil {
		t.Errorf("the second worker: %v", err)
	}
	mu.Lock()
	during := len(sent)
	mu.Unlock()
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if during != 0 {
		t.Errorf("the second worker sent %d notices the first held", during)
	}
	for _, id := range want {
		if sent[id] != 1 {
			t.Errorf("notice %s sent %d times, want once", id, sent[id])
		}
	}
	if left, err := store.ClaimNotices(ctx, ada.User.ID); err != nil || len(left) != 0 {
		t.Errorf("left %+v, %v", left, err)
	}
}
