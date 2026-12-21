// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/rules"
)

// A rule or a task is marked copied only as the copy read it, a task
// whose next run moved on as well; each is then set as its workflow is.
func TestACopiedSourceIsMarkedAsReadAndSet(t *testing.T) {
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
	marked, err := copies.MarkCopied(t.Context(), rule, rules[0].Read)
	if err != nil || marked {
		t.Errorf("the edited rule marked: %v %v", marked, err)
	}
	marked, err = copies.MarkCopied(t.Context(), task, tasks[0].Read)
	if err != nil || !marked {
		t.Errorf("the task that ran marked: %v %v", marked, err)
	}
	if _, err := copies.MarkCopied(t.Context(), uuid.NewV7(), tasks[0].Read); !errors.Is(err, module.ErrCopySourceGone) {
		t.Errorf("a source deleted meanwhile: %v", err)
	}
	got, err := copies.CopiedSources(t.Context(), uuid.UUID{}, 10)
	if err != nil || !slices.Equal(got, []uuid.UUID{task}) {
		t.Errorf("copied sources %v %v; want the task", got, err)
	}
	states(t, copies, map[uuid.UUID]module.CopySource{rule: module.CopySourceUncopied, task: module.CopySourceActive, uuid.NewV7(): module.CopySourceGone})
	setAsItsWorkflow(t, copies, rule, task)
}

// setAsItsWorkflow sets the rule and the task as a workflow would.
func setAsItsWorkflow(t *testing.T, copies *postgres.Copies, rule, task uuid.UUID) {
	t.Helper()
	// Set as its workflow is: paused, active again, and gone; a task
	// paused goes.
	for _, to := range []module.CopySource{module.CopySourcePaused, module.CopySourceActive} {
		if err := copies.SetCopySource(t.Context(), rule, to); err != nil {
			t.Fatal(err)
		}
		states(t, copies, map[uuid.UUID]module.CopySource{rule: to})
	}
	if err := copies.SetCopySource(t.Context(), task, module.CopySourcePaused); err != nil {
		t.Fatal(err)
	}
	if err := copies.SetCopySource(t.Context(), rule, module.CopySourceGone); err != nil {
		t.Fatal(err)
	}
	states(t, copies, map[uuid.UUID]module.CopySource{rule: module.CopySourceGone, task: module.CopySourceGone})
}

// states: each id's source is as want says.
func states(t *testing.T, copies *postgres.Copies, want map[uuid.UUID]module.CopySource) {
	t.Helper()
	for id, w := range want {
		got, err := copies.CopySource(t.Context(), id)
		if err != nil || got != w {
			t.Errorf("%v: %q %v; want %q", id, got, err, w)
		}
	}
}

// The copy may mark a rule between an operation's read and its write: the
// write sees the mark under the row lock and changes nothing.
func TestARuleReadBeforeItsCopyStays(t *testing.T) {
	pool, _ := testdb.New(t)
	at := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	copies, store := postgres.NewCopies(pool, func() time.Time { return at }), postgres.NewEventRules(pool)
	r := rules.Rule{
		ID: uuid.NewV7(), ChannelID: uuid.NewV7(), AssistantID: uuid.NewV7(), Name: "Triage", Kind: rules.KindMessage,
		Words: []string{"bug"}, Instruction: "Triage it.", CreatedAt: at, UpdatedAt: at,
	}
	if err := store.InsertRule(t.Context(), r, 10, assistant.Event{}); err != nil {
		t.Fatal(err)
	}
	read, err := copies.UncopiedRules(t.Context(), uuid.UUID{}, 10)
	if err != nil || len(read) != 1 {
		t.Fatalf("rules %+v %v", read, err)
	}
	marked, err := copies.MarkCopied(t.Context(), r.ID, read[0].Read)
	if err != nil || !marked {
		t.Fatalf("marked %v %v", marked, err)
	}
	changed := r
	changed.Name, changed.UpdatedAt = "Pages", at.Add(time.Minute)
	err = store.UpdateRule(t.Context(), changed, r.UpdatedAt, assistant.Event{})
	if !errors.Is(err, rules.ErrCopied) {
		t.Errorf("update: %v", err)
	}
	err = store.DeleteRule(t.Context(), r.ID, assistant.Event{})
	if !errors.Is(err, rules.ErrCopied) {
		t.Errorf("delete: %v", err)
	}
	got, err := store.Rule(t.Context(), r.ID)
	if err != nil || got.Name != "Triage" {
		t.Errorf("the rule changed: %+v %v", got, err)
	}
}
