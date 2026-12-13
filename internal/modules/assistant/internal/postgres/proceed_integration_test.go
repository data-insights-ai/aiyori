// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"io/fs"
	"strings"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
)

// The proceed rules migration 00019 finds become the trust rules that
// lift no more than they did: without targets of their tools, with
// destination targets of those, with any other target or of another
// scope none (removed). The action check then refuses proceed.
func TestProceedRulesBecomeTrustRules(t *testing.T) {
	app, name := testdb.New(t)
	// The migration runs as the schema's owner, as the test's rows do.
	owner := testdb.Pool(t, name, "postgres")
	ctx := t.Context()
	// The check as it was before 00019, which admits proceed.
	asOwner(t, owner, `ALTER TABLE assistant.hooks
		DROP CONSTRAINT hooks_action_check,
		ADD CONSTRAINT hooks_action_check CHECK (action IN ('allow', 'deny', 'confirm', 'proceed', 'trust', 'redact', 'cap')),
		ADD CONSTRAINT hooks_proceed_check CHECK (
			action <> 'proceed' OR (scope = 'organization' AND cardinality(tools) > 0 AND NOT ('*' = ANY (tools))))`)
	at := time.Now().UTC()
	want := map[uuid.UUID]string{
		insertProceed(t, owner, at, "tools"):                                              "tool",
		insertProceed(t, owner, at, "domain", "mail:@example.org", "host:**.example.org"): "target",
		insertProceed(t, owner, at, "other", "mail:@example.org", "tools/my_mail_send"):   "",
	}
	up, err := fs.ReadFile(postgres.Migrations(), "00019_proceed_gone.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(up), "-- +goose Up")
	asOwner(t, owner, body)
	for id, level := range want {
		var action, got string
		err := app.Pool().QueryRow(ctx, "SELECT action, coalesce(level, '') FROM assistant.hooks WHERE id = $1", id).Scan(&action, &got)
		switch {
		case level == "" && err == nil:
			t.Errorf("%s was kept as %s %s", id, action, got)
		case level != "" && (err != nil || action != "trust" || got != level):
			t.Errorf("%s became %s %s, want trust %s: %v", id, action, got, level, err)
		}
	}
	if _, err := proceedRule(t, owner, at, "after"); err == nil {
		t.Error("a proceed rule was admitted after 00019")
	}
}

// asOwner runs sql as the schema's owner.
func asOwner(t *testing.T, owner *pgxbackend.Pool, sql string) {
	t.Helper()
	if _, err := owner.Pool().Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

// insertProceed writes a proceed rule of my_mail_send, as the schema's
// owner, and returns its id.
func insertProceed(t *testing.T, owner *pgxbackend.Pool, at time.Time, name string, targets ...string) uuid.UUID {
	t.Helper()
	id, err := proceedRule(t, owner, at, name, targets...)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// proceedRule writes a proceed rule of my_mail_send.
func proceedRule(t *testing.T, owner *pgxbackend.Pool, at time.Time, name string, targets ...string) (uuid.UUID, error) {
	t.Helper()
	id := uuid.NewV7()
	if targets == nil {
		targets = []string{}
	}
	_, err := owner.Pool().Exec(t.Context(), `INSERT INTO assistant.hooks
		(id, scope, owner_id, name, action, tools, targets, pattern, max_chars, priority, mode, created_by, created_at)
		VALUES ($1, 'organization', $2, $3, 'proceed', '{my_mail_send}', $4, '', 0, 0, 'active', $2, $5)`, id, uuid.UUID{}, name, targets, at)
	return id, err
}
