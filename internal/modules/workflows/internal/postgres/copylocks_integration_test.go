// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/workflowstest"
)

var errAfterTheMark = errors.New("a step after the mark failed")

// A copy that fails after it marked its source and stored its workflow
// leaves neither: the source's mark, written by its own module in the
// copy's transaction, rolls back with the workflow, so the next round
// copies the source again instead of taking it for one whose copy went.
func TestACopyThatFailsLeavesItsSourceUncopied(t *testing.T) {
	pool, store := open(t)
	ctx := context.Background()
	w := workflow(uuid.NewV7(), "Triage")
	at := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	_, err := pool.Pool().Exec(ctx, `INSERT INTO assistant.event_rules
		(id, channel_id, assistant_id, name, kind, words, instruction, created_by, created_at, updated_at)
		VALUES ($1, $2, $3, 'Triage', 'message', '{bug}', 'Triage it.', $4, $5, $5)`, w.ID, w.ChannelID, uuid.NewV7(), w.OwnerID, at)
	if err != nil {
		t.Fatal(err)
	}
	err = store.InCopy(ctx, w.ID, func(ctx context.Context) error {
		if _, err := pool.Querier(ctx).Exec(ctx, `UPDATE assistant.event_rules SET copied_at = $2 WHERE id = $1`, w.ID, at); err != nil {
			return err
		}
		if _, err := store.InsertCopy(ctx, workflows.Copy{Workflow: w}); err != nil {
			return err
		}
		return errAfterTheMark
	})
	if !errors.Is(err, errAfterTheMark) {
		t.Fatalf("the copy: %v", err)
	}
	var marked bool
	if err := pool.Pool().QueryRow(ctx, `SELECT copied_at IS NOT NULL FROM assistant.event_rules WHERE id = $1`, w.ID).Scan(&marked); err != nil || marked {
		t.Errorf("the rule marked %v, %v; want it uncopied", marked, err)
	}
	st, err := store.CopyOf(ctx, w.ID)
	if err != nil || st.Found || st.Deleted {
		t.Errorf("the copy %+v, %v; want none", st, err)
	}
}

// A copy deleted while another replica waits to copy its source is not
// copied again: the deletion holds the copy lock, as Retiring.Delete
// takes it, and the replica, waiting on it, then finds the tombstone.
func TestACopyDeletedWhileAnotherReplicaCopiesStaysDeleted(t *testing.T) {
	pool, store := open(t)
	ctx := context.Background()
	w := workflow(uuid.NewV7(), "Alerts")
	if _, err := store.InsertCopy(ctx, workflows.Copy{Workflow: w}); err != nil {
		t.Fatal(err)
	}
	deleted, release := make(chan error, 1), make(chan struct{})
	var deleting, copying sync.WaitGroup
	deleting.Go(func() {
		_ = store.InCopy(ctx, w.ID, func(ctx context.Context) error {
			err := store.Delete(ctx, w.ID, workflowstest.NoHolds, workflows.Event{WorkflowID: w.ID})
			deleted <- err
			<-release
			return err
		})
	})
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	var added bool
	var st workflows.CopyState
	var copyErr error
	copying.Go(func() {
		copyErr = store.InCopy(ctx, w.ID, func(ctx context.Context) error {
			var err error
			if st, err = store.CopyOf(ctx, w.ID); err != nil {
				return err
			}
			added, err = store.InsertCopy(ctx, workflows.Copy{Workflow: w})
			return err
		})
	})
	testdb.AwaitLockWait(t, pool, 1)
	close(release)
	deleting.Wait()
	copying.Wait()
	if copyErr != nil || !st.Deleted || added {
		t.Errorf("after the deletion: %+v, added again %v, %v", st, added, copyErr)
	}
	if _, err := store.Workflow(ctx, w.ID); !errors.Is(err, workflows.ErrNotFound) {
		t.Errorf("the deleted copy came back: %v", err)
	}
}

// A held copy that ran once (an erased owner's, paused ownerLost) is not
// dropped with its source: its runs may be held, and only Delete honors
// the holds.
func TestAHeldCopyThatRanIsNotDropped(t *testing.T) {
	_, store := open(t)
	ctx := context.Background()
	w := workflow(uuid.NewV7(), "Ran")
	if _, err := store.InsertCopy(ctx, workflows.Copy{Workflow: w}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ErasePerson(ctx, w.OwnerID, time.Now(), workflowstest.NoHolds); err != nil {
		t.Fatal(err)
	}
	read, err := store.Workflow(ctx, w.ID)
	if err != nil || !workflows.Held(read) {
		t.Fatalf("after the erasure: %+v %v; want it held as ownerLost", read, err)
	}
	dropped, err := store.DropHeldCopy(ctx, w.ID, workflows.Event{WorkflowID: w.ID})
	if err != nil || dropped {
		t.Errorf("the copy that ran dropped %v, %v", dropped, err)
	}
	if _, err := store.Workflow(ctx, w.ID); err != nil {
		t.Errorf("the copy that ran is gone: %v", err)
	}
}
