// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/postgres"
)

// What erasing leaves in the table, which no port reads (the contract
// holds the rest): the row stays as a tombstone without address or name.
func TestAnErasedAccountLeavesATombstone(t *testing.T) {
	pool, _ := testdb.New(t)
	store := postgres.NewStore(pool)
	ctx := t.Context()
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	bob := identity.User{
		ID: uuid.NewV7(), Kind: identity.KindPerson, Email: "bob@example.org", DisplayName: "Bob", Role: identity.RoleMember,
		Handle: make([]byte, 32), CreatedAt: now,
	}
	if err := store.InsertUser(ctx, bob); err != nil {
		t.Fatal(err)
	}
	if _, err := store.EraseUser(ctx, bob.ID, now); err != nil {
		t.Fatal(err)
	}
	var name string
	var email *string
	err := pool.Pool().QueryRow(ctx, "SELECT display_name, email FROM identity.users WHERE id = $1", bob.ID).Scan(&name, &email)
	if err != nil || email != nil || name == "Bob" {
		t.Errorf("the tombstone: %q, %v, %v", name, email, err)
	}
}
