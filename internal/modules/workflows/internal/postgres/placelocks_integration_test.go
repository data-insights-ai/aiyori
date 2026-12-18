// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// lockPlace takes the lock of a workflow's account in a channel in tx,
// as the store's InPlace does.
func lockPlace(t *testing.T, tx pgx.Tx, workflowID, channelID uuid.UUID) {
	t.Helper()
	_, err := tx.Exec(t.Context(), "SELECT pg_advisory_xact_lock(hashtextextended('workflow-place:' || $1::uuid::text || ':' || $2::uuid::text, 0))",
		workflowID, channelID)
	if err != nil {
		t.Fatal(err)
	}
}

// A leave from a channel waits for a join there that is under way: it
// then finds the place the join recorded, instead of forgetting a place
// the join is about to record and leaving a member nobody tracks.
func TestALeaveWaitsForAJoinInTheSamePlace(t *testing.T) {
	pool, store := open(t)
	workflowID, accountID, channelID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	joining := hold(t, pool)
	lockPlace(t, joining, workflowID, channelID)
	if _, err := joining.Exec(t.Context(), "INSERT INTO workflows.account_places (account_id, channel_id) VALUES ($1, $2)", accountID, channelID); err != nil {
		t.Fatal(err)
	}
	var places []uuid.UUID
	var err error
	waitFor(t, pool, joining, func() {
		err = store.InPlace(context.Background(), workflowID, channelID, func(ctx context.Context) error {
			places, err = store.AccountPlaces(ctx, accountID)
			return err
		})
	})
	if err != nil || !slices.Contains(places, channelID) {
		t.Errorf("the leave saw places %v (%v); want the joined one", places, err)
	}
	// Another channel's lock is no wait.
	other := hold(t, pool)
	lockPlace(t, other, workflowID, uuid.NewV7())
	ran := false
	if err := store.InPlace(t.Context(), workflowID, channelID, func(context.Context) error { ran = true; return nil }); err != nil || !ran {
		t.Errorf("beside another channel's lock: ran %v, %v", ran, err)
	}
}
