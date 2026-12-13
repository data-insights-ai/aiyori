// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/notify"
	"github.com/data-insights-ai/aiyori/internal/notify/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// 00015: the rows written without a subject while 00014 rolled out get
// what 00014 gave the older ones before group_id goes: a linked group's
// notice its group, a reminder its kind, asked and page, an action item
// its kind, a removal its removed; a row with a subject keeps it. A
// direct message's notification goes.
func TestRowsWithoutASubjectGetTheirFieldsBeforeGroupIDGoes(t *testing.T) {
	pool, name := testdb.New(t)
	owner := testdb.Pool(t, name, "postgres")
	ctx := t.Context()
	asOwner := func(sql string, args ...any) {
		t.Helper()
		if _, err := owner.Pool().Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// The column as it was before 00015.
	asOwner("ALTER TABLE notify.notifications ADD COLUMN group_id uuid")
	group, subject := uuid.NewV7(), uuid.NewV7()
	row := func(source string, groupID *uuid.UUID, subjectKind *string) uuid.UUID {
		id := uuid.NewV7()
		asOwner(`INSERT INTO notify.notifications (id, recipient_id, request_id, source, created_at, group_id, subject_kind, subject_id)
			VALUES ($1, $2, $1, $3, now(), $4, $5::text, CASE WHEN $5::text IS NULL THEN NULL ELSE $6::uuid END)`,
			id, uuid.NewV7(), source, groupID, subjectKind, subject)
		return id
	}
	kept := "group"
	want := map[uuid.UUID]notify.Notification{
		row("groupJoined", &group, nil):   {Subject: notify.Subject{Kind: "group", ID: group}},
		row("groupLeft", &group, nil):     {Subject: notify.Subject{Kind: "group", ID: group}, Removed: true},
		row("groupUnlinked", &group, nil): {Subject: notify.Subject{Kind: "group", ID: group}, Removed: true},
		row("reminder", nil, nil):         {Subject: notify.Subject{Kind: "reminder"}, Asked: true, Link: "/reminders"},
		row("actionItem", nil, nil):       {Subject: notify.Subject{Kind: "actionItem"}},
		row("mention", nil, nil):          {},
		row("groupLeft", nil, &kept):      {Subject: notify.Subject{Kind: "group", ID: subject}},
	}
	up, err := fs.ReadFile(postgres.Migrations(), "00015_group_id_gone.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(up), "-- +goose Up")
	direct := row("direct", nil, nil)
	asOwner(body)
	store := postgres.NewStore(pool, outbox.NewWriter(outbox.Table(pool), nil))
	for id, w := range want {
		got, err := store.Notification(ctx, id)
		if err != nil || got.Subject != w.Subject || got.Asked != w.Asked || got.Link != w.Link || got.Removed != w.Removed {
			t.Errorf("%s %s: %+v %v, want %+v", id, got.Source, got, err, w)
		}
	}
	if _, err := store.Notification(ctx, direct); !errors.Is(err, notify.ErrNotFound) {
		t.Errorf("a direct message's notification: %v", err)
	}
}
