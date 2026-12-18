// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"bytes"
	"net/url"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/invitations"
)

// `aiyori invite` works in a workspace that has an admin: the invitation
// tells the admins' open lists through the outbox, which the operator's
// store writes.
func TestTheOperatorInvitesBesideAnAdmin(t *testing.T) {
	pool, _ := testdb.New(t)
	ctx := t.Context()
	store := notifyingIdentities(pool)
	admin := identity.User{
		ID: uuid.New(), Kind: identity.KindPerson, Email: "ada@example.org", DisplayName: "Ada",
		Role: identity.RoleAdmin, Handle: bytes.Repeat([]byte{1}, 32), CreatedAt: time.Now(),
	}
	if err := store.InsertUser(ctx, admin); err != nil {
		t.Fatal(err)
	}
	ids, err := cores.OperatorIdentity(store, &url.URL{Scheme: "https", Host: "chat.example"})
	if err != nil {
		t.Fatal(err)
	}

	issued, err := invitations.New(ids, store).Bootstrap(ctx, "grace@example.org", identity.RoleAdmin)
	if err != nil || issued.Link == "" {
		t.Fatalf("the operator's invitation beside an admin: %+v, %v", issued, err)
	}
}
