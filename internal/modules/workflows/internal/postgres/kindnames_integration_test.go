// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/modules/workflows/internal/postgres"
)

// A text that only quotes the old names, which 00018 never rewrites.
const quoted = `Say \"kind\": \"assistant\" and \"assistantId\": x`

// candidateDefinition is a version with an agent and a record step in a condition,
// under the names given.
func candidateDefinition(agent, field, record string) string {
	return `{"trigger": {"kind": "command", "command": "go"}, "steps": [
	  {"id": "c", "kind": "condition", "comparisons": [], "then": [
	    {"id": "a", "kind": "` + agent + `", "` + field + `": "0190a4c4-0000-7000-8000-000000000001", "instruction": "` + quoted + `"},
	    {"id": "e", "kind": "` + record + `", "entryKind": "decision", "text": "x"}],
	   "otherwise": [{"id": "p", "kind": "post", "text": "` + quoted + `"}]}]}`
}

const untouchedDefinition = `{"trigger": {"kind": "member"}, "steps": [{"id": "p", "kind": "post", "text": "` + quoted + `"}]}`

// seedCandidate stores what a 0.5.0 release candidate wrote: a workflow
// with the old names in its version, a run, its steps, its pause and the
// policy, and one without them.
func seedCandidate(t *testing.T, exec func(string, ...any)) (renamed, kept, run uuid.UUID) {
	t.Helper()
	renamed, kept, run, channel := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for n, id := range []uuid.UUID{renamed, kept} {
		reason := map[bool]string{true: "assistantLost", false: "failures"}[id == renamed]
		exec(`INSERT INTO workflows.workflows (id, scope, channel_id, owner_id, name, enabled, version, created_at, updated_at, paused_reason)
			VALUES ($1, 'channel', $2, uuidv7(), $3, false, 1, now(), now(), $4)`, id, channel, "w"+string(rune('a'+n)), reason)
	}
	exec(`INSERT INTO workflows.versions (workflow_id, version, definition, created_at)
		VALUES ($1, 1, $2::jsonb, now()), ($3, 1, $4::jsonb, now())`,
		renamed, candidateDefinition("assistant", "assistantId", "entry"), kept, untouchedDefinition)
	exec(`INSERT INTO workflows.runs (id, workflow_id, version, channel_id, state, trigger, trigger_key, depth, data,
			position, deadline, error, created_at, updated_at, ended_at)
		VALUES ($1, $2, 1, $3, 'failed', 'command', 'k', 0, '{}', '/steps/0', now(), 'assistantLimit', now(), now(), now())`,
		run, renamed, channel)
	exec(`INSERT INTO workflows.run_steps (run_id, path, step_id, kind, state, effect_id, error, started_at) VALUES
		($1, '/steps/0/then/0', 'a', 'assistant', 'failed', uuidv7(), 'assistantLost', now()),
		($1, '/steps/0/then/1', 'e', 'entry', 'succeeded', uuidv7(), NULL, now())`, run)
	exec(`INSERT INTO workflows.channel_pauses (workflow_id, channel_id, reason, paused_at)
		VALUES ($1, $2, 'assistantLimit', now())`, renamed, channel)
	exec(`INSERT INTO workflows.policy (version, creators, step_kinds, workflows_per_channel, runs_per_hour, runs_at_once,
		failures_before_pause, run_depth, retention_days, updated_at) VALUES (1, 'managers', '{post,assistant,entry}', 50, 120, 10, 5, 3, 0, now())`)
	return renamed, kept, run
}

// 00018: what a 0.5.0 release candidate stored takes the new names: the
// kinds and the agent's field in every version, nested steps too, but
// never a text that only quotes them; a run's steps, errors and pause
// reasons; the policy's kinds. A definition without them stays as it is.
func TestStoredWorkflowsTakeTheNewStepNames(t *testing.T) {
	_, name := testdb.New(t)
	owner := testdb.Pool(t, name, "postgres").Pool()
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := owner.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	renamed, kept, run := seedCandidate(t, exec)

	up, err := fs.ReadFile(postgres.Migrations(), "00018_step_kind_names.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(up), "-- +goose Up")
	exec(body)

	var same bool
	err = owner.QueryRow(ctx, `SELECT definition = $2::jsonb FROM workflows.versions WHERE workflow_id = $1`,
		renamed, candidateDefinition("agent", "agentId", "record")).Scan(&same)
	if err != nil || !same {
		t.Errorf("the renamed definition matches: %v, %v", same, err)
	}
	err = owner.QueryRow(ctx, `SELECT definition = $2::jsonb FROM workflows.versions WHERE workflow_id = $1`, kept, untouchedDefinition).Scan(&same)
	if err != nil || !same {
		t.Errorf("the untouched definition stayed: %v, %v", same, err)
	}
	var kinds, errs []string
	err = owner.QueryRow(ctx, `SELECT array_agg(kind ORDER BY path), array_agg(coalesce(error, '') ORDER BY path)
		FROM workflows.run_steps WHERE run_id = $1`, run).Scan(&kinds, &errs)
	if err != nil || !slices.Equal(kinds, []string{"agent", "record"}) || !slices.Equal(errs, []string{"agentLost", ""}) {
		t.Errorf("the run's steps: %v %v, %v", kinds, errs, err)
	}
	var runError, reason, pause, keptReason string
	err = owner.QueryRow(ctx, `SELECT r.error, w.paused_reason, p.reason, k.paused_reason
		FROM workflows.runs r, workflows.workflows w, workflows.channel_pauses p, workflows.workflows k
		WHERE r.id = $1 AND w.id = $2 AND p.workflow_id = $2 AND k.id = $3`, run, renamed, kept).Scan(&runError, &reason, &pause, &keptReason)
	if err != nil || runError != "agentLimit" || reason != "agentLost" || pause != "agentLimit" || keptReason != "failures" {
		t.Errorf("errors and reasons: %q %q %q %q, %v", runError, reason, pause, keptReason, err)
	}
	var allowed []string
	err = owner.QueryRow(ctx, `SELECT step_kinds FROM workflows.policy`).Scan(&allowed)
	if err != nil || !slices.Equal(allowed, []string{"post", "agent", "record"}) {
		t.Errorf("the policy's kinds: %v, %v", allowed, err)
	}
}
