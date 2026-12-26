// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/unrecorded"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/chat/channels"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/realtime"
)

// serveRole is the api on the test services as serve wires it: its database
// and its background tasks, not started.
func serveRole(t *testing.T) (*pgxbackend.Pool, map[string]func(context.Context) error) {
	t.Helper()
	pool, infra, tasks := roleInfrastructure(t, "aiyori_app")
	// The key complianceOn seals the same chain with.
	t.Setenv("AUDIT_CHAIN_KEY", strings.Repeat("03", 32))
	cfg, err := loadServeConfig()
	if err != nil {
		t.Fatal(err)
	}
	newIdentity, scopes, err := cores.Identity(cfg.publicURL, origin(cfg.publicURL), cfg.demo.SessionLength())
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	rt, err := realtime.NewServer(t.Context(), logger, testRealtimeSettings(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.router(logger, "test", rt, membackend.New(), newIdentity, scopes, new(unrecorded.Outer))(infra)
	return pool, tasks
}

// workflowsOps are the workflows module's operations as serve answers them.
func workflowsOps(t *testing.T, built []module.Built) api.WorkflowsOperations {
	t.Helper()
	for _, b := range built {
		if part, ok := b.API.(api.WorkflowsPart); ok {
			return part.WorkflowsOperations
		}
	}
	t.Fatal("no workflows module")
	return nil
}

// A workflow goes from its trigger over all its steps to its end in the
// api as serve wires it, with nothing in between replaced: the store, the
// outbox and its relay, the modules' queues and the workflows' round. One
// starts with a message, one is due by its schedule. Each step commits the
// job of the next, which no fake shows to be refused.
func TestAWorkflowRunsFromItsTriggerToItsEnd(t *testing.T) {
	pool, tasks := serveRole(t)
	w := complianceOn(t, pool, time.Now)
	owner := person(t, pool, identity.RoleMember)
	ada := as(owner, identity.RoleMember)
	general := must(w.parts.Channels.CreateChannel(ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	ops := workflowsOps(t, w.built)
	create := func(name, definition string) uuid.UUID {
		t.Helper()
		var body api.WorkflowRequest
		request := `{"scope":"channel","channelId":"` + general.ID.String() + `","name":"` + name + `","definition":` + definition + `}`
		if err := json.Unmarshal([]byte(request), &body); err != nil {
			t.Fatal(err)
		}
		made := must(ops.CreateWorkflow(ada, api.CreateWorkflowRequestObject{Body: &body}))(t)
		return uuid.UUID(made.(api.CreateWorkflow201JSONResponse).Id)
	}
	byMessage := create("By message", `{"trigger":{"kind":"message"},"steps":[
		{"id":"ack","kind":"post","text":"Noted"},
		{"id":"keep","kind":"record","entryKind":"decision","text":"{{trigger.text}}"},
		{"id":"look","kind":"remind","personId":"{{trigger.author}}","text":"Look again","inMinutes":60}]}`)
	bySchedule := create("By schedule", `{"trigger":{"kind":"schedule","everyMinutes":60},"steps":[
		{"id":"tick","kind":"post","thread":"none","text":"Tick"},
		{"id":"keep","kind":"record","entryKind":"decision","text":"It ticked"}]}`)
	// Due as soon as it is written, so the round's first pass fires it; a
	// time before the workflow's last change would fire nothing.
	if _, err := pool.Pool().Exec(t.Context(), `INSERT INTO workflows.schedules (workflow_id, version, due_at) VALUES ($1, 1, $2)`,
		bySchedule, time.Now()); err != nil {
		t.Fatal(err)
	}
	must(w.parts.Messages.Post(ada, general.ID, chat.NewMessage{Markdown: "We ship on Friday"}))(t)

	bothEnded := func(ctx context.Context, _ int) bool {
		return exists(pool, "SELECT 1 FROM workflows.runs WHERE ended_at IS NOT NULL HAVING count(DISTINCT workflow_id) = 2")(ctx)
	}
	if err := checkUntilShutdown(t.Context(), tasks, bothEnded, 2*time.Minute, "audit-chain-key", "connector-entries"); err != nil {
		t.Errorf("%v\nruns: %v\njobs: %v", err, runsOf(t, pool), jobsOf(t, pool))
	}
	runs := runsOf(t, pool)
	for id, want := range map[uuid.UUID]string{
		byMessage:  "message succeeded: ack succeeded, keep succeeded, look succeeded",
		bySchedule: "schedule succeeded: tick succeeded, keep succeeded",
	} {
		if !slices.Equal(runs[id], []string{want}) {
			t.Errorf("runs %q, want one: %s", runs[id], want)
		}
	}
	var entries, reminders int
	err := pool.Pool().QueryRow(t.Context(), `SELECT (SELECT count(*) FROM memory.entries), (SELECT count(*) FROM reminders.reminders WHERE user_id = $1)`,
		owner).Scan(&entries, &reminders)
	if err != nil || entries != 2 || reminders != 1 {
		t.Errorf("%d entries, %d reminders, %v; want what the steps did, once each", entries, reminders, err)
	}
}

// What an assistant does as it answers a message of a workflow's run is an
// effect of that run (docs/explanation/workflows.md, "Loops"): its answer
// names the run, and its tools' grant the workflow and the run's depth, for
// a person's own workflow, which posts as them, as for a channel's.
func TestAnAssistantARunMentionsWorksForThatRun(t *testing.T) {
	pool, tasks := serveRole(t)
	w := complianceOn(t, pool, time.Now)
	ada := as(person(t, pool, identity.RoleMember), identity.RoleMember)
	general := must(w.parts.Channels.CreateChannel(ada, channels.NewChannel{Name: "general", Kind: chat.KindPublic}))(t)
	bot := uuid.NewV7()
	if err := identitypostgres.NewStore(pool).InsertUser(t.Context(), identity.User{
		ID: bot, Kind: identity.KindAssistant, DisplayName: "Helper", Initials: "HE", Role: identity.RoleMember,
		Handle: slices.Repeat([]byte(bot.String()[:16]), 2), CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	must(w.parts.Channels.AddMember(ada, general.ID, bot))(t)
	ops := workflowsOps(t, w.built)
	for _, scope := range []string{`"scope":"person"`, `"scope":"channel","channelId":"` + general.ID.String() + `"`} {
		var body api.WorkflowRequest
		request := `{` + scope + `,"name":"Summary","definition":{"trigger":{"kind":"message","place":"` + general.ID.String() + `"},"steps":[
			{"id":"ask","kind":"post","place":"` + general.ID.String() + `","thread":"none","text":"<@` + bot.String() + `> bring the summary up to date"}]}}`
		if err := json.Unmarshal([]byte(request), &body); err != nil {
			t.Fatal(err)
		}
		must(ops.CreateWorkflow(ada, api.CreateWorkflowRequestObject{Body: &body}))(t)
	}
	must(w.parts.Messages.Post(ada, general.ID, chat.NewMessage{Markdown: "The plan changed"}))(t)
	bothEnded := func(ctx context.Context, _ int) bool {
		return exists(pool, "SELECT 1 FROM workflows.runs WHERE ended_at IS NOT NULL HAVING count(DISTINCT workflow_id) = 2")(ctx)
	}
	if err := checkUntilShutdown(t.Context(), tasks, bothEnded, 2*time.Minute, "audit-chain-key", "connector-entries"); err != nil {
		t.Errorf("%v\nruns: %v\njobs: %v", err, runsOf(t, pool), jobsOf(t, pool))
	}
	var answers, ofRuns int
	err := pool.Pool().QueryRow(t.Context(), `SELECT count(*),
			count(*) FILTER (WHERE r.id IS NOT NULL AND g.workflow_id = r.workflow_id AND g.run_depth = r.depth)
		FROM chat.messages m JOIN assistant.run_tool_grants g ON g.run_id = m.id
			LEFT JOIN workflows.run_steps s ON s.effect_id = m.answer_to LEFT JOIN workflows.runs r ON r.id = s.run_id AND r.id = m.answer_workflow_run
		WHERE m.author_id = $1`, bot).Scan(&answers, &ofRuns)
	if err != nil || answers != 2 || ofRuns != 2 {
		t.Errorf("%d answers, %d of the runs that asked, %v; want 2 and 2", answers, ofRuns, err)
	}
}

// runsOf are the runs of each workflow, each as its trigger, its state and
// its steps in order.
func runsOf(t *testing.T, pool *pgxbackend.Pool) map[uuid.UUID][]string {
	t.Helper()
	rows, err := pool.Pool().Query(t.Context(), `SELECT r.workflow_id, r.trigger || ' ' || r.state || coalesce(' ' || r.error, '') || ': ' ||
		coalesce((SELECT string_agg(s.step_id || ' ' || s.state || coalesce(' ' || s.error, ''), ', ' ORDER BY s.path)
			FROM workflows.run_steps s WHERE s.run_id = r.id), '') FROM workflows.runs r ORDER BY r.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[uuid.UUID][]string{}
	for rows.Next() {
		var id uuid.UUID
		var run string
		if err := rows.Scan(&id, &run); err != nil {
			t.Fatal(err)
		}
		out[id] = append(out[id], run)
	}
	return out
}

// jobsOf are the jobs in the queue that are not done, for a failed test.
func jobsOf(t *testing.T, pool *pgxbackend.Pool) string {
	t.Helper()
	rows, err := pool.Pool().Query(t.Context(), `SELECT kind || ' ' || queue || ' ' || state || ' ' || coalesce(errors[1] ->> 'error', '')
		FROM jobs.river_job WHERE state <> 'completed'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var job string
		if err := rows.Scan(&job); err != nil {
			t.Fatal(err)
		}
		out = append(out, job)
	}
	return strings.Join(out, "; ")
}
