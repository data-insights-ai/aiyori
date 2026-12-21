// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
)

// A rule or a task is marked copied only as the copy read it, a task
// whose next run moved on as well; a rule paused for its stopped copy
// runs again once the copy is enabled again.
func TestACopiedSourceIsMarkedAsReadAndResumed(t *testing.T) {
	pool, _ := testdb.New(t)
	at := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	copies := postgres.NewCopies(pool, func() time.Time { return at })
	db := pool.Querier(t.Context())
	rule, task, channel, agent, person := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	_, err := db.Exec(t.Context(), `INSERT INTO assistant.event_rules
		(id, channel_id, assistant_id, name, kind, words, instruction, created_by, created_at, updated_at)
		VALUES ($1, $2, $3, 'Triage', 'message', '{bug}', 'Triage it.', $4, $5, $5)`, rule, channel, agent, person, at)
	if err == nil {
		_, err = db.Exec(t.Context(), `INSERT INTO assistant.tasks
			(id, kind, assistant_id, user_id, asked, instruction, run_at, repeat, time_zone, created_at, person_set)
			VALUES ($1, 'recurring', $2, $3, 'direct', 'Plan my day', $4, 'daily', 'Europe/Vienna', $4, true)`, task, agent, person, at)
	}
	if err != nil {
		t.Fatal(err)
	}
	rules, err := copies.UncopiedRules(t.Context(), uuid.UUID{}, 10)
	if err != nil || len(rules) != 1 {
		t.Fatalf("rules %+v %v", rules, err)
	}
	tasks, err := copies.UncopiedTasks(t.Context(), uuid.UUID{}, 10)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks %+v %v", tasks, err)
	}
	if _, err := db.Exec(t.Context(), `UPDATE assistant.event_rules SET instruction = 'Triage it now.', updated_at = $2 WHERE id = $1`,
		rule, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	// The task ran: its next run is a day later, at the same time.
	if _, err := db.Exec(t.Context(), `UPDATE assistant.tasks SET run_at = $2 WHERE id = $1`, task, at.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if marked, err := copies.MarkCopied(t.Context(), rule, rules[0].Read); err != nil || marked {
		t.Errorf("the edited rule marked: %v %v", marked, err)
	}
	if marked, err := copies.MarkCopied(t.Context(), task, tasks[0].Read); err != nil || !marked {
		t.Errorf("the task that ran marked: %v %v", marked, err)
	}
	if _, err := copies.MarkCopied(t.Context(), uuid.NewV7(), tasks[0].Read); !errors.Is(err, module.ErrCopySourceGone) {
		t.Errorf("a source deleted meanwhile: %v", err)
	}
	there(t, copies, rule, task)
	if _, err := db.Exec(t.Context(), `UPDATE assistant.event_rules SET paused = true, copied_at = $2 WHERE id = $1`, rule, at); err != nil {
		t.Fatal(err)
	}
	if err := copies.ResumeCopy(t.Context(), rule); err != nil {
		t.Fatal(err)
	}
	var paused bool
	if err := db.QueryRow(t.Context(), `SELECT paused FROM assistant.event_rules WHERE id = $1`, rule).Scan(&paused); err != nil || paused {
		t.Errorf("the rule resumed: paused %v, %v", paused, err)
	}
}

// there: a rule counts as there always, a task only when asked for, an
// unknown id never.
func there(t *testing.T, copies *postgres.Copies, rule, task uuid.UUID) {
	t.Helper()
	for _, c := range []struct {
		id        uuid.UUID
		withTasks bool
		want      bool
	}{{rule, false, true}, {task, false, false}, {task, true, true}, {uuid.NewV7(), true, false}} {
		if got, err := copies.CopySourceThere(t.Context(), c.id, c.withTasks); err != nil || got != c.want {
			t.Errorf("%v with tasks %v: there %v %v; want %v", c.id, c.withTasks, got, err, c.want)
		}
	}
}
