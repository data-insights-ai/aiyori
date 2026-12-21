// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"crypto/sha256"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/integrations"
	workflowswire "github.com/data-insights-ai/aiyori/internal/modules/workflows/wire"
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
		for set, n := range v049 {
			out[set] = n
		}
		for set, n := range map[string]int{
			"public.identity_migrations": 37, "public.chat_migrations": 57, "public.notify_migrations": 17, "public.invocations_migrations": 9,
			"public.assistant_migrations": 29, "public.integrations_migrations": 9, "public.memory_migrations": 9,
			"public.templates_migrations": 1, "public.workflows_migrations": 17,
		} {
			out[set] = n
		}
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
// workflows by itself, and they deliver: the old URL's token starts the
// copy, a call goes through the outgoing webhook's row signed with its
// secret. The integration's key is revoked as the release before reads
// it. Running it again adds nothing; disabling, rotating and deleting a
// copy writes the source row, so a rollback fires nothing more.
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
			hooks := offerOf[*integrations.Service](t, w.built, integrations.ModuleName)
			core := w.core
			core.Copies = providedCopies(w.built)
			copier := workflowswire.Copier(core, hooks)
			n, err := copier.Copy(t.Context())
			if err != nil || n != 5 {
				t.Fatalf("copied %d: %v", n, err)
			}
			again, err := copier.Copy(t.Context())
			if err != nil || again != 0 {
				t.Errorf("a second copy copied %d: %v", again, err)
			}
			checkCopies(t, migrate, r)
			checkDelivers(t, hooks, r)
			checkRollbackWidensNothing(t, pool, migrate, hooks, r)
		})
	}
}

func offerOf[T comparable](t *testing.T, built []module.Built, name string) T {
	t.Helper()
	for _, b := range built {
		if o, ok := b.Offers.(T); ok && b.Name == name {
			return o
		}
	}
	var none T
	t.Fatalf("module %s offers no %T", name, none)
	return none
}

func providedCopies(built []module.Built) module.Copies {
	for _, b := range built {
		if b.Copies != nil {
			return b.Copies
		}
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
// owner's recurring task of their own assistant; with workflows, rc.1's
// own workflow named as the incoming webhook.
func seed(t *testing.T, migrate string, workflows bool) release {
	t.Helper()
	db := conn(t, migrate)
	r := release{ids: map[string]uuid.UUID{}, token: "incoming-token", before: time.Now().Add(-time.Hour)}
	for _, k := range []string{"owner", "account", "assistant", "channel", "incoming", "outgoing", "rule", "followUp", "task", "key"} {
		r.ids[k] = uuid.NewV7()
	}
	if workflows {
		r.ids["rc1"] = uuid.NewV7()
	}
	hash := sha256.Sum256([]byte(r.token))
	r.incomingSalt, r.outgoingSalt = []byte("0123456789abcdef"), []byte("fedcba9876543210")
	handle := func(b byte) []byte { return slices.Repeat([]byte{b}, 32) }
	stmts := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO identity.users (id, email, display_name, role, webauthn_handle, created_at, kind)
			VALUES ($1, 'owner@example.org', 'Owner', 'member', $2, $3, 'person')`, []any{r.ids["owner"], handle(1), r.before}},
		{`INSERT INTO identity.users (id, display_name, role, webauthn_handle, created_at, kind, created_by)
			VALUES ($1, 'CI', 'member', $2, $3, 'service', $4)`, []any{r.ids["account"], handle(2), r.before, r.ids["owner"]}},
		{`INSERT INTO identity.users (id, display_name, role, webauthn_handle, created_at, kind, owner_id, initials)
			VALUES ($1, 'Helper', 'member', $2, $3, 'assistant', $4, 'HE')`, []any{r.ids["assistant"], handle(3), r.before, r.ids["owner"]}},
		{`INSERT INTO identity.api_keys (id, user_id, name, secret_hash, scopes, created_by, created_at, expires_at)
			VALUES ($1, $2, 'tool', $3, '{chat:read}', $4, $5, $6)`, []any{r.ids["key"], r.ids["account"], handle(4), r.ids["owner"], r.before, r.before.Add(24 * time.Hour)}},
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
		{`INSERT INTO assistant.tasks (id, kind, assistant_id, user_id, asked, instruction, run_at, repeat, time_zone, created_at)
			VALUES ($1, 'recurring', $2, $3, 'direct', 'Plan my day', $4, 'daily', 'Europe/Vienna', $5)`,
			[]any{r.ids["task"], r.ids["assistant"], r.ids["owner"], r.before.Add(2 * time.Hour), r.before}},
	}
	if workflows {
		stmts = append(stmts, struct {
			sql  string
			args []any
		}{`INSERT INTO workflows.workflows (id, scope, channel_id, owner_id, name, enabled, version, created_at, updated_at)
			VALUES ($1, 'channel', $2, $3, 'Alerts', false, 1, $4, $4)`, []any{r.ids["rc1"], r.ids["channel"], r.ids["owner"], r.before}})
	}
	for _, s := range stmts {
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
	for _, k := range []string{"incoming", "outgoing", "rule", "followUp", "task"} {
		var name string
		var enabled bool
		err := db.QueryRow(t.Context(), `SELECT name, enabled FROM workflows.workflows WHERE id = $1`, r.ids[k]).Scan(&name, &enabled)
		if err != nil || !enabled && k != "followUp" {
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
		+ (SELECT count(*) FROM assistant.event_rules WHERE copied_at IS NOT NULL) + (SELECT count(*) FROM assistant.tasks WHERE copied_at IS NOT NULL)`).Scan(&copied)
	if err != nil || copied != 5 {
		t.Errorf("marked copied: %d %v", copied, err)
	}
	var revoked, keyless bool
	err = db.QueryRow(t.Context(), `SELECT revoked_at IS NOT NULL, EXISTS (SELECT FROM identity.keyless_accounts WHERE user_id = $2)
		FROM identity.api_keys WHERE id = $1`, r.ids["key"], r.ids["account"]).Scan(&revoked, &keyless)
	if err != nil || !revoked || !keyless {
		t.Errorf("the integration's key: revoked %v, keyless %v, %v", revoked, keyless, err)
	}
}

// checkDelivers: the old URL's token starts the incoming webhook's copy;
// a call of the outgoing webhook's copy to its URL is queued on its row,
// which signs it with the secret the release before derived.
func checkDelivers(t *testing.T, hooks *integrations.Service, r release) {
	t.Helper()
	if err := hooks.VerifyWorkflowToken(t.Context(), r.ids["incoming"], r.token); err != nil {
		t.Errorf("the old token at the copy: %v", err)
	}
	if _, err := hooks.ReceiveWorkflow(t.Context(), r.ids["incoming"], []byte(`{"text":"disk full"}`)); err != nil {
		t.Errorf("a post to the copy: %v", err)
	}
	call := uuid.NewV7()
	err := hooks.Call(t.Context(), integrations.Call{
		ID: call, WorkflowID: r.ids["outgoing"], URL: "https://ci.example.org/hook",
		Body: func(endpoint uuid.UUID) ([]byte, error) {
			if endpoint != r.ids["outgoing"] {
				t.Errorf("the call goes through %s, not the webhook's row", endpoint)
			}
			return []byte(`{}`), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	row, err := hooks.Signer(t.Context(), integrations.Integration{ID: r.ids["outgoing"], Kind: integrations.KindOutgoing, SecretSalt: r.outgoingSalt})
	if err != nil || string(row.SecretSalt) != string(r.outgoingSalt) {
		t.Errorf("signer %+v %v", row, err)
	}
}

// checkRollbackWidensNothing: what the release before reads after a
// rollback follows the copies, written as the api's login changes them:
// a rotated token and secret land on the webhook's row, a disabled rule
// is paused, a disabled webhook paused, a disabled task gone, a deleted
// webhook gone.
func checkRollbackWidensNothing(t *testing.T, pool *pgxbackend.Pool, migrate string, hooks *integrations.Service, r release) {
	t.Helper()
	ctx := t.Context()
	issued, err := hooks.IssueWorkflowToken(ctx, r.ids["incoming"])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hooks.RotateWorkflowSecret(ctx, r.ids["outgoing"]); err != nil {
		t.Fatal(err)
	}
	app := pool.Pool()
	if _, err := app.Exec(ctx, `UPDATE workflows.workflows SET enabled = false WHERE id = ANY($1)`,
		[]uuid.UUID{r.ids["incoming"], r.ids["rule"], r.ids["task"]}); err != nil {
		t.Fatalf("disable as the api: %v", err)
	}
	if _, err := app.Exec(ctx, `DELETE FROM workflows.workflows WHERE id = $1`, r.ids["outgoing"]); err != nil {
		t.Fatalf("delete as the api: %v", err)
	}
	db := conn(t, migrate)
	// As v0.4.9 reads them: its VerifyToken, ActiveEventRules, the
	// tasks' claim and its webhooks' list.
	var tokenHash []byte
	var paused bool
	err = db.QueryRow(ctx, `SELECT token_hash, paused_at IS NOT NULL FROM integrations.integrations WHERE id = $1`, r.ids["incoming"]).Scan(&tokenHash, &paused)
	want := sha256.Sum256([]byte(issued.Token))
	if err != nil || string(tokenHash) != string(want[:]) || !paused {
		t.Errorf("the incoming webhook's row: token rotated %v, paused %v, %v", string(tokenHash) == string(want[:]), paused, err)
	}
	var salt []byte
	if err := db.QueryRow(ctx, `SELECT secret_salt FROM integrations.integrations WHERE id = $1`, r.ids["outgoing"]).Scan(&salt); err == nil {
		t.Errorf("the deleted outgoing webhook's row stays")
	}
	var rulePaused bool
	if err := db.QueryRow(ctx, `SELECT paused FROM assistant.event_rules WHERE id = $1`, r.ids["rule"]).Scan(&rulePaused); err != nil || !rulePaused {
		t.Errorf("the rule: paused %v, %v", rulePaused, err)
	}
	var tasks int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM assistant.tasks WHERE id = $1`, r.ids["task"]).Scan(&tasks); err != nil || tasks != 0 {
		t.Errorf("the disabled task's row: %d %v", tasks, err)
	}
}
