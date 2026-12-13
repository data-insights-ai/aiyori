// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"

	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/postgres"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/runs"
	"github.com/data-insights-ai/aiyori/internal/modules/assistant/internal/sandbox"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// sandboxQueue records what the store enqueues in its transactions.
type sandboxQueue struct {
	started []uuid.UUID
	resumed []uuid.UUID
}

func (q *sandboxQueue) EnqueueSandboxTx(_ context.Context, _ pgx.Tx, id uuid.UUID) error {
	q.started = append(q.started, id)
	return nil
}

func (q *sandboxQueue) ResumeTx(_ context.Context, _ pgx.Tx, _ chat.AnswerJob, id uuid.UUID) error {
	q.resumed = append(q.resumed, id)
	return nil
}

// The runs of scripts as the work login: admission within the capacity,
// places, the end that resumes the answer and starts the next, a wait
// that expires canceling its run, and output dropped with the rounds.
func TestSandboxRunsAgainstPostgreSQL(t *testing.T) {
	app, name := testdb.New(t)
	pool := testdb.Pool(t, name, "aiyori_work")
	queue := &sandboxQueue{}
	store := postgres.NewSandboxes(pool, queue)
	hooks := postgres.NewHooks(pool, outbox.NewWriter(outbox.Table(pool), nil), queue)
	ctx := t.Context()
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	l := sandbox.SandboxLimits{
		Servers: map[string]int{"offline": 2}, Capacity: runs.Resources{CPUMillis: 500, MemoryMiB: 1024}, PerPerson: 3, PerChannel: 3, PerTemplate: 3,
	}
	skill := uuid.NewV7()
	first, second, third, places := queueThree(t, store, hooks, app, queue, l, skill, at)
	if places != [3]int{0, 1, 2} || len(queue.started) != 1 || queue.started[0] != first.ID {
		t.Fatalf("places %v, started %v", places, queue.started)
	}
	if _, err := store.Result(ctx, first.Job.ReplyID, "1"); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a running run has a result: %v", err)
	}
	inputsOf(t, postgres.NewScriptInputs(app), first, second)
	got, err := store.Run(ctx, first.ID)
	if err != nil || got.State != sandbox.SandboxRunning || got.Args[0] != "rows.csv" || got.Resources.Timeout != 30*time.Second ||
		got.Job.ReplyID == (uuid.UUID{}) {
		t.Fatalf("run %+v, %v", got, err)
	}
	got.State, got.ExitCode, got.Output = sandbox.SandboxDone, 3, "converted"
	placings, err := store.Finish(ctx, got, l, at.Add(time.Minute))
	if err != nil || len(queue.resumed) != 1 || queue.resumed[0] != first.ConfirmationID || len(queue.started) != 2 || len(placings) != 2 {
		t.Fatalf("finish: %+v, resumed %v, started %v, %v", placings, queue.resumed, queue.started, err)
	}
	if ended, err := store.Result(ctx, got.Job.ReplyID, "1"); err != nil || ended.ExitCode != 3 || ended.Output != "converted" {
		t.Errorf("result %+v, %v", ended, err)
	}
	// The second runs now, but its person said yes without reading.
	if _, err := postgres.NewScriptInputs(app).KeyRun(ctx, second.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a run without the yes to reading gets a key: %v", err)
	}
	// The third's answer gave up: its run never starts.
	if expired, err := hooks.Expire(ctx, third.ConfirmationID, at.Add(2*time.Hour)); err != nil || !expired {
		t.Fatalf("expire: %v, %v", expired, err)
	}
	if run, _ := store.Run(ctx, third.ID); run.State != sandbox.SandboxCanceled {
		t.Errorf("third %s", run.State)
	}
	if err := hooks.Prune(ctx, at.Add(-time.Hour), at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if ended, _ := store.Result(ctx, got.Job.ReplyID, "1"); ended.Output != "" {
		t.Errorf("output kept: %q", ended.Output)
	}
	// A run whose job is gone holds no capacity past its time.
	if _, err := store.Admit(ctx, l, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if run, _ := store.Run(ctx, second.ID); run.State != sandbox.SandboxFailed {
		t.Errorf("stuck run %s", run.State)
	}
}

// inputsOf checks that the api, as its own login, finds the inputs and
// the key's run of the running run, which got the yes, and not of the
// queued one.
func inputsOf(t *testing.T, inputs *postgres.ScriptInputs, running, queued sandbox.SandboxRun) {
	t.Helper()
	ctx := t.Context()
	if who, err := inputs.InputOf(ctx, running.ID, input); err != nil || who.RequestedBy != running.Job.RequestedBy || who.ChannelID != running.Job.ChannelID {
		t.Errorf("input of the running run: %+v %v", who, err)
	}
	if _, err := inputs.InputOf(ctx, queued.ID, input); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("input of a queued run: %v", err)
	}
	run, err := inputs.KeyRun(ctx, running.ID)
	if err != nil || run.RequestedBy != running.Job.RequestedBy || run.ChannelID != running.Job.ChannelID || run.Timeout != 30*time.Second {
		t.Errorf("the running run's key: %+v %v", run, err)
	}
	if _, err := inputs.KeyRun(ctx, queued.ID); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a queued run's key: %v", err)
	}
}

// input is a file every queued run reads.
var input = uuid.NewV7()

const hex64 = "0000000000000000000000000000000000000000000000000000000000000000"

// queueRun queues a run of skill for the call of a new answer and returns
// it with its place.
func queueRun(t *testing.T, store *postgres.Sandboxes, l sandbox.SandboxLimits, skill uuid.UUID, call string, at time.Time,
	read func(j chat.AnswerJob, call string) uuid.UUID,
) (sandbox.SandboxRun, int) {
	t.Helper()
	j := mentionJob()
	var readConfirmation uuid.UUID
	if read != nil {
		readConfirmation = read(j, call)
	}
	c := runs.Confirmation{
		ID: uuid.NewV7(), Kind: runs.ConfirmationSandbox, Job: j, Call: runs.ToolCall{ID: call, Name: "run_skill_script"},
		Target: "skills/convert", State: runs.ConfirmationPending, CreatedAt: at, ExpiresAt: at.Add(time.Hour),
	}
	run := sandbox.SandboxRun{
		ID: uuid.NewV7(), ConfirmationID: c.ID, Job: j, CallID: call, SkillID: skill, Digest: "sha256:" + hex64, Script: "scripts/convert.py",
		Args: []string{"rows.csv"}, Inputs: []uuid.UUID{input}, Network: "offline", ReadConfirmation: readConfirmation,
		Resources: runs.Resources{CPUMillis: 500, MemoryMiB: 256, Timeout: 30 * time.Second},
	}
	placings, err := store.Queue(t.Context(), c, run, l, at)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range placings {
		if p.RunID == run.ID {
			return run, p.Place
		}
	}
	t.Fatalf("no placing of %s: %+v", call, placings)
	return run, 0
}

// A browser run keeps its steps, the api counts its screenshots while it
// runs, at most three, as its own login, and the run keeps their ids.
func TestBrowserRunsAgainstPostgreSQL(t *testing.T) {
	app, name := testdb.New(t)
	pool := testdb.Pool(t, name, "aiyori_work")
	store := postgres.NewSandboxes(pool, &sandboxQueue{})
	ctx := t.Context()
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	l := sandbox.SandboxLimits{
		Servers: map[string]int{"internet": 1}, Capacity: runs.Resources{CPUMillis: 2000, MemoryMiB: 4096}, PerPerson: 3, PerChannel: 3, PerTemplate: 3,
	}
	j := mentionJob()
	c := runs.Confirmation{
		ID: uuid.NewV7(), Kind: runs.ConfirmationSandbox, Job: j, Call: runs.ToolCall{ID: "b1", Name: "use_browser"},
		Target: "browser", State: runs.ConfirmationPending, CreatedAt: at, ExpiresAt: at.Add(time.Hour),
	}
	run := sandbox.SandboxRun{
		ID: uuid.NewV7(), ConfirmationID: c.ID, Job: j, CallID: "b1", Kind: sandbox.SandboxBrowser, SkillID: runs.BrowserTemplate,
		Digest: "sha256:" + hex64, Script: "browser", Steps: []runs.BrowserStep{{Action: "navigate", URL: "https://example.com/"}, {Action: "screenshot"}},
		Network: "internet", Resources: runs.Resources{CPUMillis: 1000, MemoryMiB: 1536, Timeout: 2 * time.Minute},
	}
	outputs := postgres.NewRunOutputs(app)
	if _, err := store.Queue(ctx, c, run, l, at); err != nil {
		t.Fatal(err)
	}
	shot := sandbox.OutputFile{Name: "screenshot-1.jpeg", JPEG: true}
	if _, err := outputs.ClaimOutput(ctx, run.ID, sandbox.OutputFile{Name: "page.svg"}, 3); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a screenshot that is no JPEG: %v", err)
	}
	for i := range 3 {
		claim, err := outputs.ClaimOutput(ctx, run.ID, shot, 3)
		if err != nil || claim.Kind != sandbox.SandboxBrowser || claim.ReplyID != j.ReplyID || claim.AssistantID != j.AssistantID {
			t.Fatalf("claim %d: %+v %v", i, claim, err)
		}
	}
	if _, err := outputs.ClaimOutput(ctx, run.ID, shot, 3); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("a fourth screenshot: %v", err)
	}
	got, err := store.Run(ctx, run.ID)
	if err != nil || got.Kind != sandbox.SandboxBrowser || len(got.Steps) != 2 || got.Steps[0].URL != "https://example.com/" || got.Args != nil {
		t.Fatalf("run %+v, %v", got, err)
	}
	shots := []uuid.UUID{uuid.NewV7()}
	got.State, got.Output, got.Outputs = sandbox.SandboxDone, "[]", shots
	if _, err := store.Finish(ctx, got, l, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if ended, err := store.Result(ctx, j.ReplyID, "b1"); err != nil || len(ended.Outputs) != 1 || ended.Outputs[0] != shots[0] {
		t.Errorf("result %+v, %v", ended, err)
	}
	if _, err := outputs.ClaimOutput(ctx, run.ID, shot, 3); !errors.Is(err, assistant.ErrNotFound) {
		t.Errorf("an ended run took a screenshot: %v", err)
	}
}

// readConfirmation has the work role ask j's person whether its script may
// read the channel and the api record their decision, read or not; it
// returns the confirmation.
func readConfirmation(t *testing.T, work, api *postgres.Hooks, j chat.AnswerJob, call string, read bool, at time.Time) uuid.UUID {
	t.Helper()
	c := runs.Confirmation{
		ID: uuid.NewV7(), Kind: runs.ConfirmationPerson, Job: j, Call: runs.ToolCall{ID: call, Name: "run_skill_script"},
		Target: "skills/digest", State: runs.ConfirmationPending, CreatedAt: at, ExpiresAt: at.Add(time.Hour), ReadsChannel: true,
	}
	if err := work.Ask(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if decided, err := api.Decide(t.Context(), c, runs.ConfirmationConfirmed, read, at); err != nil || !decided {
		t.Fatalf("decide: %v, %v", decided, err)
	}
	return c.ID
}

// queueThree queues three runs of skill: the first's person let its
// script read the channel (the work role asks, the api records the yes),
// the second's said yes without reading, the third was asked nothing.
func queueThree(t *testing.T, store *postgres.Sandboxes, work *postgres.Hooks, app *pgxbackend.Pool, queue *sandboxQueue, l sandbox.SandboxLimits,
	skill uuid.UUID, at time.Time,
) (first, second, third sandbox.SandboxRun, places [3]int) {
	t.Helper()
	api := postgres.NewHooks(app, outbox.NewWriter(outbox.Table(app), nil), queue)
	var runs [3]sandbox.SandboxRun
	granted := func(read bool) func(chat.AnswerJob, string) uuid.UUID {
		return func(j chat.AnswerJob, call string) uuid.UUID {
			return readConfirmation(t, work, api, j, call, read, at)
		}
	}
	for i, read := range []func(chat.AnswerJob, string) uuid.UUID{granted(true), granted(false), nil} {
		runs[i], places[i] = queueRun(t, store, l, skill, strconv.Itoa(i+1), at, read)
	}
	queue.resumed = nil // the decisions' own
	return runs[0], runs[1], runs[2], places
}

// Only the api records a yes to reading: the work role can neither set
// nor insert one.
func TestOnlyTheAPIRecordsAYesToReading(t *testing.T) {
	app, name := testdb.New(t)
	pool := testdb.Pool(t, name, "aiyori_work")
	queue := &sandboxQueue{}
	work := postgres.NewHooks(pool, outbox.NewWriter(outbox.Table(pool), nil), queue)
	api := postgres.NewHooks(app, outbox.NewWriter(outbox.Table(app), nil), queue)
	j := mentionJob()
	refused := readConfirmation(t, work, api, j, "1", false, time.Now())
	if _, err := pool.Pool().Exec(t.Context(), "UPDATE assistant.confirmations SET read_granted = true WHERE id = $1", refused); err == nil {
		t.Error("the work role set read_granted")
	}
	_, err := pool.Pool().Exec(t.Context(), "INSERT INTO assistant.confirmations"+
		" (id, reply_id, message_id, channel_id, assistant_id, requested_by, asked, call, turns, target, hook_id, state,"+
		" created_at, expires_at, reads_channel, read_granted)"+
		" VALUES ($1, $1, $1, $1, $1, $1, 'mention', '{}', '[]', 'x', $1, 'confirmed', now(), now(), true, true)", uuid.NewV7())
	if err == nil {
		t.Error("the work role inserted a yes to reading")
	}
}

// A yes counts only for its own answer's call, once: a run that names
// another answer's yes or another call's gets no key, and no second run
// takes the same yes.
func TestARunsKeyNeedsTheYesOfItsOwnCall(t *testing.T) {
	app, name := testdb.New(t)
	pool := testdb.Pool(t, name, "aiyori_work")
	queue := &sandboxQueue{}
	store := postgres.NewSandboxes(pool, queue)
	work := postgres.NewHooks(pool, outbox.NewWriter(outbox.Table(pool), nil), queue)
	api := postgres.NewHooks(app, outbox.NewWriter(outbox.Table(app), nil), queue)
	keys := postgres.NewScriptInputs(app)
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	l := sandbox.SandboxLimits{
		Servers: map[string]int{"offline": 9}, Capacity: runs.Resources{CPUMillis: 9000, MemoryMiB: 9000}, PerPerson: 9, PerChannel: 9, PerTemplate: 9,
	}
	skill := uuid.NewV7()
	var kept uuid.UUID
	cases := map[string]func(j chat.AnswerJob, call string) uuid.UUID{
		"another answer's yes": func(j chat.AnswerJob, call string) uuid.UUID {
			j.ReplyID = uuid.NewV7()
			return readConfirmation(t, work, api, j, call, true, at)
		},
		"another call's yes": func(j chat.AnswerJob, _ string) uuid.UUID {
			return readConfirmation(t, work, api, j, "other-call", true, at)
		},
		"its own yes": func(j chat.AnswerJob, call string) uuid.UUID {
			kept = readConfirmation(t, work, api, j, call, true, at)
			return kept
		},
	}
	for name, read := range cases {
		run, _ := queueRun(t, store, l, skill, name, at, read)
		_, err := keys.KeyRun(t.Context(), run.ID)
		if own := name == "its own yes"; own != (err == nil) {
			t.Errorf("%s: %v", name, err)
		}
	}
	j := mentionJob()
	c := runs.Confirmation{
		ID: uuid.NewV7(), Kind: runs.ConfirmationSandbox, Job: j, Call: runs.ToolCall{ID: "again", Name: "run_skill_script"},
		Target: "skills/convert", State: runs.ConfirmationPending, CreatedAt: at, ExpiresAt: at.Add(time.Hour),
	}
	again := sandbox.SandboxRun{
		ID: uuid.NewV7(), ConfirmationID: c.ID, Job: j, CallID: "again", SkillID: skill, Digest: "sha256:" + hex64, Script: "scripts/convert.py",
		Args: []string{}, Network: "offline", Resources: runs.Resources{CPUMillis: 500, MemoryMiB: 256, Timeout: 30 * time.Second}, ReadConfirmation: kept,
	}
	if _, err := store.Queue(t.Context(), c, again, l, at); err == nil {
		t.Error("a second run took the same yes")
	}
}

// mentionJob is a new answer to a mention, every id fresh.
func mentionJob() chat.AnswerJob {
	return chat.AnswerJob{
		ReplyID: uuid.NewV7(), MessageID: uuid.NewV7(), ChannelID: uuid.NewV7(), AssistantID: uuid.NewV7(),
		RequestedBy: uuid.NewV7(), Asked: chat.AskedByMention,
	}
}
