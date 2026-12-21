// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/chat"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
)

// The last migration of each set that v0.4.9 and v0.5.0-rc.1 had; 0 for a
// set they did not have yet. rc.1 had workflows of its own, whose names a
// copy may meet.
var (
	v049 = map[string]int{
		"public.identity_migrations": 32, "public.chat_migrations": 42, "public.notify_migrations": 15, "public.compliance_migrations": 1,
		"public.drafts_migrations": 1, "public.reminders_migrations": 1, "public.scheduledmessages_migrations": 7, "public.memory_migrations": 1,
		"public.invocations_migrations": 0, "public.assistant_migrations": 25, "public.connectors_migrations": 12, "public.emoji_migrations": 1,
		"public.imports_migrations": 5, "public.previews_migrations": 1, "public.groups_migrations": 4, "public.scim_migrations": 0,
		"public.demo_migrations": 0, "public.delivery_migrations": 3, "public.integrations_migrations": 8, "public.gifs_migrations": 1,
		"public.dictation_migrations": 1, "public.scanning_migrations": 1, "public.meetings_migrations": 12, "public.google_migrations": 0,
		"public.shares_migrations": 4, "public.holds_migrations": 2, "public.encryption_migrations": 1, "public.workflows_migrations": 0,
		"public.templates_migrations": 0, "public.agents_migrations": 0, "public.mcp_migrations": 0,
	}
	rc1 = func() map[string]int {
		out := map[string]int{}
		maps.Copy(out, v049)
		maps.Copy(out, map[string]int{
			"public.identity_migrations": 37, "public.chat_migrations": 57, "public.notify_migrations": 17, "public.invocations_migrations": 9,
			"public.assistant_migrations": 29, "public.integrations_migrations": 9, "public.memory_migrations": 9,
			"public.templates_migrations": 1, "public.workflows_migrations": 17,
		})
		return out
	}()
)

// release is what an upgrade starts from: a database seeded as the
// release left it.
type release struct {
	ids                        map[string]uuid.UUID
	token                      string
	incomingSalt, outgoingSalt []byte
	before                     time.Time
}

// The upgrade copies a v0.4.9 database's, and a v0.5.0-rc.1 database's,
// incoming and outgoing webhooks, event rules and recurring tasks into
// workflows by itself, as the api's first round of the copy after the
// migrations: each a workflow of its id, the integration's key revoked
// as the release before reads it, and the incoming webhook's old URL and
// token deliver to its copy. Disabling and deleting a copy, as the api's
// login does, writes the source rows, so a rollback fires nothing more.
func TestTheUpgradeCopiesIntegrationsRulesAndTasks(t *testing.T) {
	for name, last := range map[string]map[string]int{"v0.4.9": v049, "v0.5.0-rc.1": rc1} {
		t.Run(name, func(t *testing.T) {
			pool, migrate := testdb.Release(t, last)
			r := seed(t, migrate, last["public.workflows_migrations"] > 0)
			if err := migrations.Up(t.Context(), migrate, false, func(string, int) {}); err != nil {
				if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
					t.Fatalf("upgrade: %s: %s (%s)", pg.Code, pg.Message, pg.Where)
				}
				t.Fatalf("upgrade: %v", err)
			}
			w := complianceOn(t, pool, time.Now)
			copyOnce(t, w, 6)
			checkCopies(t, migrate, r)
			checkDelivers(t, w.built, migrate, r)
			checkCommand(t, w.built, migrate, r)
			checkRollbackWidensNothing(t, w, pool, migrate, r)
		})
	}
}

// copyOnce runs the api's background copy until its first round logged
// that it copied or settled want.
func copyOnce(t *testing.T, w complianceWorld, want int64) {
	t.Helper()
	task, ok := w.tasks["workflows-copies"]
	if !ok {
		t.Fatal("the workflows module runs no copy")
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- task(ctx) }()
	round := <-w.rounds
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var handled int64
	round.Attrs(func(a slog.Attr) bool {
		if a.Key == "handled" {
			handled = a.Value.Int64()
		}
		return true
	})
	if round.Level != slog.LevelInfo || handled != want {
		round.Attrs(func(a slog.Attr) bool { t.Log(a); return true })
		t.Fatalf("the first round: %s, %d copied", round.Level, handled)
	}
}

// roundLog hands on what the copy's rounds log.
type roundLog chan<- slog.Record

func (roundLog) Enabled(context.Context, slog.Level) bool { return true }
func (l roundLog) WithAttrs([]slog.Attr) slog.Handler     { return l }
func (l roundLog) WithGroup(string) slog.Handler          { return l }

func (l roundLog) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "workflows copies" {
		l <- r.Clone()
	}
	return nil
}

func conn(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(t.Context()) })
	return c
}

// seed writes, as the release before would, a channel owner with an
// incoming and an outgoing webhook, the outgoing one's account with a key
// an admin issued, a message rule and an action item rule, and the
// owner's recurring task of their own agent; with workflows, rc.1's
// own workflow named as the incoming webhook.
func seed(t *testing.T, migrate string, workflows bool) release {
	t.Helper()
	db := conn(t, migrate)
	r := release{ids: map[string]uuid.UUID{}, token: "incoming-token", before: time.Now().Add(-time.Hour)}
	for _, k := range []string{"owner", "account", "assistant", "channel", "incoming", "outgoing", "rule", "followUp", "task", "key", "admin", "bot", "command"} {
		r.ids[k] = uuid.NewV7()
	}
	if workflows {
		r.ids["rc1"] = uuid.NewV7()
	}
	hash := sha256.Sum256([]byte(r.token))
	r.incomingSalt, r.outgoingSalt = []byte("0123456789abcdef"), []byte("fedcba9876543210")
	handle := func(b byte) []byte { return slices.Repeat([]byte{b}, 32) }
	stmts := []statement{
		{`INSERT INTO identity.users (id, email, display_name, role, webauthn_handle, created_at, kind)
			VALUES ($1, 'owner@example.org', 'Owner', 'member', $2, $3, 'person')`, []any{r.ids["owner"], handle(1), r.before}},
		{`INSERT INTO identity.users (id, display_name, role, webauthn_handle, created_at, kind, created_by)
			VALUES ($1, 'CI', 'member', $2, $3, 'service', $4)`, []any{r.ids["account"], handle(2), r.before, r.ids["owner"]}},
		{`INSERT INTO identity.users (id, display_name, role, webauthn_handle, created_at, kind, owner_id, initials)
			VALUES ($1, 'Helper', 'member', $2, $3, 'assistant', $4, 'HE')`, []any{r.ids["assistant"], handle(3), r.before, r.ids["owner"]}},
		{`INSERT INTO chat.channels (id, kind, name, created_by, created_at) VALUES ($1, 'public', 'ops', $2, $3)`,
			[]any{r.ids["channel"], r.ids["owner"], r.before}},
		{`INSERT INTO chat.members (channel_id, user_id, role, joined_at) VALUES ($1, $2, 'owner', $4), ($1, $3, 'member', $4)`,
			[]any{r.ids["channel"], r.ids["owner"], r.ids["account"], r.before}},
		{`INSERT INTO identity.api_keys (id, user_id, name, secret_hash, scopes, created_by, created_at, expires_at)
			VALUES ($1, $2, 'tool', $3, '{chat:read}', $4, $5, $6)`,
			[]any{r.ids["key"], r.ids["account"], handle(4), r.ids["owner"], r.before, r.before.Add(24 * time.Hour)}},
		{`INSERT INTO integrations.integrations (id, kind, name, channel_id, account_id, url, token_hash, secret_salt, created_by, created_at)
			VALUES ($1, 'incoming', 'Alerts', $2, $3, 'https://ops.example.org/answers', $4, $5, $6, $7)`,
			[]any{r.ids["incoming"], r.ids["channel"], r.ids["account"], hash[:], r.incomingSalt, r.ids["owner"], r.before}},
		{`INSERT INTO integrations.integrations (id, kind, name, channel_id, account_id, url, trigger_words, secret_salt, created_by, created_at)
			VALUES ($1, 'outgoing', 'CI', $2, $3, 'https://ci.example.org/hook', '{deploy}', $4, $5, $6)`,
			[]any{r.ids["outgoing"], r.ids["channel"], r.ids["account"], r.outgoingSalt, r.ids["owner"], r.before}},
		{`INSERT INTO assistant.event_rules (id, channel_id, assistant_id, name, kind, words, instruction, created_by, created_at, updated_at)
			VALUES ($1, $2, $3, 'Triage', 'message', '{bug}', 'Triage it.', $4, $5, $5)`,
			[]any{r.ids["rule"], r.ids["channel"], r.ids["assistant"], r.ids["owner"], r.before}},
		{`INSERT INTO assistant.event_rules (id, channel_id, assistant_id, name, kind, after_minutes, created_by, created_at, updated_at)
			VALUES ($1, $2, $3, 'Chase', 'actionItem', 60, $4, $5, $5)`,
			[]any{r.ids["followUp"], r.ids["channel"], r.ids["assistant"], r.ids["owner"], r.before}},
		{`INSERT INTO assistant.tasks (id, kind, assistant_id, user_id, asked, instruction, run_at, repeat, time_zone, created_at, person_set)
			VALUES ($1, 'recurring', $2, $3, 'direct', 'Plan my day', $4, 'daily', 'Europe/Vienna', $5, true)`,
			[]any{r.ids["task"], r.ids["assistant"], r.ids["owner"], r.before.Add(2 * time.Hour), r.before}},
	}
	if workflows {
		stmts = append(stmts, statement{`INSERT INTO workflows.workflows (id, scope, channel_id, owner_id, name, enabled, version, created_at, updated_at)
			VALUES ($1, 'channel', $2, $3, 'Alerts', false, 1, $4, $4)`, []any{r.ids["rc1"], r.ids["channel"], r.ids["owner"], r.before}})
	}
	for _, s := range append(stmts, commandRows(r, handle)...) {
		if _, err := db.Exec(t.Context(), s.sql, s.args...); err != nil {
			t.Fatalf("%s: %v", s.sql, err)
		}
	}
	return r
}

// checkCopies: each source is a workflow of its id, marked copied, and
// the integration's key is revoked as the release before reads it.
func checkCopies(t *testing.T, migrate string, r release) {
	t.Helper()
	db := conn(t, migrate)
	for _, k := range []string{"incoming", "outgoing", "rule", "followUp", "task", "command"} {
		var name string
		var enabled bool
		err := db.QueryRow(t.Context(), `SELECT name, enabled FROM workflows.workflows WHERE id = $1`, r.ids[k]).Scan(&name, &enabled)
		if err != nil || !enabled {
			t.Errorf("%s: workflow enabled %v: %v", k, enabled, err)
		}
	}
	var name string
	if err := db.QueryRow(t.Context(), `SELECT name FROM workflows.workflows WHERE id = $1`, r.ids["incoming"]).Scan(&name); err != nil {
		t.Fatal(err)
	}
	want := "Alerts"
	if _, rc1 := r.ids["rc1"]; rc1 {
		want = "Alerts (2)"
	}
	if name != want {
		t.Errorf("the incoming webhook's workflow is named %q", name)
	}
	var copied int
	err := db.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM integrations.integrations WHERE copied_at IS NOT NULL)
		+ (SELECT count(*) FROM assistant.event_rules WHERE copied_at IS NOT NULL)
		+ (SELECT count(*) FROM assistant.tasks WHERE copied_at IS NOT NULL)`).Scan(&copied)
	if err != nil || copied != 6 {
		t.Errorf("marked copied: %d %v", copied, err)
	}
	var revoked, keyless bool
	err = db.QueryRow(t.Context(), `SELECT revoked_at IS NOT NULL, EXISTS (SELECT FROM identity.keyless_accounts WHERE user_id = $2)
		FROM identity.api_keys WHERE id = $1`, r.ids["key"], r.ids["account"]).Scan(&revoked, &keyless)
	if err != nil || !revoked || !keyless {
		t.Errorf("the integration's key: revoked %v, keyless %v, %v", revoked, keyless, err)
	}
}

// checkDelivers: the incoming webhook's old URL with its old token posts
// through its copy in the request and answers 201 with the message, as
// the release before did, as the api serves that URL.
func checkDelivers(t *testing.T, built []module.Built, migrate string, r release) {
	t.Helper()
	var hook *module.Endpoint
	for _, b := range built {
		if b.Name == "integrations" {
			hook = b.Endpoint
		}
	}
	if hook == nil {
		t.Fatal("the integrations module serves no webhook")
	}
	handler, err := hook.Serve(module.Calls{Problem: func(w http.ResponseWriter, _ *http.Request, err error) {
		t.Errorf("the webhook answered %v", err)
		w.WriteHeader(http.StatusInternalServerError)
	}})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/hooks/"+r.ids["incoming"].String()+"?token="+r.token,
		strings.NewReader(`{"text":"disk full"}`))
	req.SetPathValue("webhookId", r.ids["incoming"].String())
	if err := hook.Verify(req); err != nil {
		t.Fatalf("the old token: %v", err)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var got struct {
		ID       uuid.UUID `json:"id"`
		AuthorID uuid.UUID `json:"authorId"`
	}
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.AuthorID != r.ids["account"] {
		t.Fatalf("the old URL answered %d: %s", rec.Code, rec.Body)
	}
	var posted int
	err = conn(t, migrate).QueryRow(t.Context(), `SELECT count(*) FROM chat.messages WHERE id = $1 AND channel_id = $2 AND author_id = $3`,
		got.ID, r.ids["channel"], r.ids["account"]).Scan(&posted)
	if err != nil || posted != 1 {
		t.Errorf("the message %s is not in the channel: %d, %v", got.ID, posted, err)
	}
}

// checkRollbackWidensNothing: what the release before reads after a
// rollback follows the copies, even changed past the module, as the next
// round of the copy settles them: a disabled webhook and rule are
// paused, a disabled task is gone, a deleted webhook is gone.
func checkRollbackWidensNothing(t *testing.T, w complianceWorld, pool *pgxbackend.Pool, migrate string, r release) {
	t.Helper()
	ctx := t.Context()
	app := pool.Pool()
	if _, err := app.Exec(ctx, `UPDATE workflows.workflows SET enabled = false WHERE id = ANY($1)`,
		[]uuid.UUID{r.ids["incoming"], r.ids["rule"], r.ids["task"], r.ids["command"]}); err != nil {
		t.Fatalf("disable as the api: %v", err)
	}
	if _, err := app.Exec(ctx, `DELETE FROM workflows.workflows WHERE id = $1`, r.ids["outgoing"]); err != nil {
		t.Fatalf("delete as the api: %v", err)
	}
	copyOnce(t, w, 5)
	db := conn(t, migrate)
	var paused, rulePaused bool
	var left int
	err := db.QueryRow(ctx, `SELECT
		(SELECT paused_at IS NOT NULL FROM integrations.integrations WHERE id = $1),
		(SELECT paused FROM assistant.event_rules WHERE id = $2),
		(SELECT count(*) FROM integrations.integrations WHERE id = $3) + (SELECT count(*) FROM assistant.tasks WHERE id = $4)`,
		r.ids["incoming"], r.ids["rule"], r.ids["outgoing"], r.ids["task"]).Scan(&paused, &rulePaused, &left)
	if err != nil || !paused || !rulePaused || left != 0 {
		t.Errorf("after the rollback: webhook paused %v, rule paused %v, %d rows left that should be gone: %v", paused, rulePaused, left, err)
	}
	var commands int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM integrations.integrations WHERE kind = 'command'`).Scan(&commands); err != nil || commands != 0 {
		t.Errorf("after the rollback the release before runs %d commands: %v", commands, err)
	}
}

// checkCommand: the registered command runs through its copy, which
// works in the channel as the command did and calls its URL, signed with
// its row; the URL does not resolve, so the call is logged as failed on
// that row and the caller told, as the command told them.
func checkCommand(t *testing.T, built []module.Built, migrate string, r release) {
	t.Helper()
	var source module.SlashCommands
	for _, b := range built {
		if b.Name == "workflows" {
			source = b.SlashCommands
		}
	}
	caller := identity.Principal{UserID: r.ids["owner"], Role: identity.RoleMember}
	ctx := identity.WithPrincipal(t.Context(), caller)
	at := module.SlashContext{Caller: caller, Channel: chat.ChannelView{ID: r.ids["channel"], Name: "ops", Kind: chat.KindPublic}}
	listed, err := source.Commands(ctx, at)
	if err != nil || !slices.ContainsFunc(listed, func(c module.SlashCommand) bool { return c.Name == "deploy" }) {
		t.Fatalf("the menu: %+v %v", listed, err)
	}
	_, ran, err := source.Run(ctx, at, module.SlashRun{Name: "deploy", Arguments: "main"})
	// The workflows module answers as integrations did: the service did not answer.
	if !ran || err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("/deploy: ran %v, %v", ran, err)
	}
	var failed int
	err = conn(t, migrate).QueryRow(t.Context(), `SELECT count(*) FROM integrations.deliveries WHERE integration_id = $1 AND status = 'failed'`,
		r.ids["command"]).Scan(&failed)
	if err != nil || failed != 1 {
		t.Errorf("the command's calls: %d failed, %v", failed, err)
	}
}

// statement is a row the release before wrote.
type statement struct {
	sql  string
	args []any
}

// commandRows are an admin's registered command, posting as its account.
func commandRows(r release, handle func(byte) []byte) []statement {
	return []statement{
		{`INSERT INTO identity.users (id, email, display_name, role, webauthn_handle, created_at, kind)
			VALUES ($1, 'admin@example.org', 'Admin', 'admin', $2, $3, 'person')`, []any{r.ids["admin"], handle(5), r.before}},
		{`INSERT INTO identity.users (id, display_name, role, webauthn_handle, created_at, kind, created_by)
			VALUES ($1, 'Deploy', 'member', $2, $3, 'service', $4)`, []any{r.ids["bot"], handle(6), r.before, r.ids["admin"]}},
		{`INSERT INTO integrations.integrations (id, kind, name, account_id, url, description, visibility, secret_salt, privileged, created_by, created_at)
			VALUES ($1, 'command', 'deploy', $2, 'https://cmd.invalid/deploy', 'Deploy a branch', 'public', $3, true, $4, $5)`,
			[]any{r.ids["command"], r.ids["bot"], r.outgoingSalt, r.ids["admin"], r.before}},
	}
}
