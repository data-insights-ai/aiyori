// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package auditing

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	kitoutbox "github.com/bds421/rho-kit/infra/outbox/postgres/v2"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	rhooutbox "github.com/bds421/rho-kit/infra/v2/outbox"
	kitauditpostgres "github.com/bds421/rho-kit/observability/auditlog/postgres/v2"
	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/app/testdb"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
	"github.com/data-insights-ai/aiyori/internal/outbox"
)

// The audit log as serve builds it, as the app login: entries go in, read
// back and verify as one chain, and the login can neither change nor
// remove one (append-only, A.8.15).
func TestTheAuditLogIsAppendOnlyInPostgreSQL(t *testing.T) {
	pool, _ := testdb.New(t)
	cfg := testAuditConfig()
	service, err := cfg.Service(cfg.Log(pool, slog.New(slog.DiscardHandler), nil), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	admin := identity.WithPrincipal(t.Context(),
		identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	ctx := audit.WithRequest(t.Context(), audit.Request{ID: "req", IP: "198.51.100.4"})
	for _, action := range []audit.Action{audit.InviteCreated, audit.UserDisabled, audit.UserEnabled} {
		service.Record(ctx, audit.Entry{Action: action, Target: "users/x", Details: map[string]string{"role": "member"}})
	}
	page, err := service.List(admin, audit.Filter{Action: audit.UserDisabled}, "", 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].IP != "198.51.100.4" || page.Items[0].RequestID != "req" {
		t.Errorf("read back %+v: %v", page.Items, err)
	}
	var head strings.Builder
	check := cfg.check(pool.Pool(), slog.New(slog.DiscardHandler), nil)
	if err := verifyChain(t.Context(), check, "", &head); err != nil || !strings.HasPrefix(head.String(), "4:") {
		t.Errorf("audit-verify: %q, %v (want the rotation marker and three entries)", head.String(), err)
	}
	var byApp int
	const byAppSQL = "SELECT count(*) FROM audit.audit_log_events WHERE written_by = 'aiyori_app'"
	if err := pool.Pool().QueryRow(t.Context(), byAppSQL).Scan(&byApp); err != nil || byApp != 4 {
		t.Errorf("%d entries name the app login as their writer: %v", byApp, err)
	}
	for _, sql := range []string{
		"UPDATE audit.audit_log_events SET action = 'x'",
		"DELETE FROM audit.audit_log_events",
		"TRUNCATE audit.audit_log_events",
	} {
		_, err := pool.Pool().Exec(context.Background(), sql)
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s as the app login: %v, want permission denied", sql, err)
		}
	}
}

func testAuditConfig() Config {
	return Config{
		ChainKeys: []kitauditlog.ChainKey{ChainKey(bytes.Repeat([]byte{3}, 32))}, CursorKey: bytes.Repeat([]byte{4}, 32),
		RetentionKey: testRetentionKey, Retention: audit.DefaultRetention,
	}
}

// Retention in PostgreSQL: the api verifies against the anchor and signs
// the cut, the audit retention login applies it, and the chain verifies
// from its watermark against the head the operator kept. The app login
// still cannot delete, and the retention login can do nothing else.
func TestAuditRetentionRunsAsItsOwnLogin(t *testing.T) {
	pool, name := testdb.New(t)
	cfg := testAuditConfig()
	// A key without a name, so no rotation marker written now comes first;
	// the entries are backdated, as only a test can.
	store := kitauditpostgres.New(pool.Pool(), kitauditpostgres.WithSchema(migrations.AuditSchema))
	log := kitauditlog.New(store, kitauditlog.WithChainKey(bytes.Repeat([]byte{3}, 32)), kitauditlog.WithCursorKey(cfg.CursorKey))
	recordAt(t, log, 3, time.Now().Add(-400*24*time.Hour))
	record(t, log, 1)
	check := chainCheck{
		log: log, records: store, checks: sqlAudit{pool.Pool()},
		RetentionKey: testRetentionKey, Retention: cfg.Retention, now: time.Now,
	}
	var verified strings.Builder
	if err := verifyChain(t.Context(), check, "", &verified); err != nil {
		t.Fatal(err)
	}
	signer, verifier := cutKeys(t)
	check.cutKey = verifier
	var cut strings.Builder
	if err := cutChain(t.Context(), check, signer, strings.TrimSpace(verified.String()), &cut); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Pool().Exec(t.Context(), "DELETE FROM audit.audit_log_events"); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("the app login deleted entries: %v", err)
	}

	retention, err := pgxpool.New(t.Context(), testdb.Server()+" dbname="+name+" user=aiyori_audit_retention")
	if err != nil {
		t.Fatal(err)
	}
	defer retention.Close()
	var pruned strings.Builder
	retained := kitauditpostgres.New(retention, kitauditpostgres.WithSchema(migrations.AuditSchema))
	err = pruneChain(t.Context(), retained, sqlAudit{retention}, verifier, testRetentionKey, field(t, cut.String(), "cut"), time.Now(), &pruned)
	if err != nil || pruned.String() != "removed 3\n" {
		t.Fatalf("audit-prune: %q, %v", pruned.String(), err)
	}
	for _, sql := range []string{
		"INSERT INTO audit.audit_log_events (id) VALUES ('x')", "UPDATE audit.audit_log_events SET action = 'x'",
		"UPDATE audit.audit_log_events SET seq = seq", "SELECT * FROM identity.users",
	} {
		if _, err := retention.Exec(t.Context(), sql); err == nil {
			t.Errorf("%s as the retention login succeeded", sql)
		}
	}

	record(t, log, 1)
	if err := verifyChain(t.Context(), check, field(t, cut.String(), "head"), &strings.Builder{}); err != nil {
		t.Errorf("the chain does not verify from its watermark against the kept head: %v", err)
	}
}

// Each entry tells the admins in its own transaction.
func TestAnEntryTellsTheAdminsInItsTransaction(t *testing.T) {
	pool, _ := testdb.New(t)
	admin := insertAdmin(t, pool)
	service, _ := toldService(t, pool, outbox.Table(pool))
	before := toldCount(t, pool, admin.ID)
	service.Record(t.Context(), audit.Entry{Action: audit.UserDisabled, Target: "users/x"})
	if told := toldCount(t, pool, admin.ID) - before; told != 1 {
		t.Errorf("audit.recorded to the admin for one entry: %d", told)
	}
}

// The work login can neither read nor append an entry: the work role
// hands its entries over through their outbox, and the api chains them
// once each, a person never as their actor, who asked only as its run
// names, and each marked as handed over: a skills import's entries too.
func TestTheWorkRoleHandsItsEntriesToTheAPI(t *testing.T) {
	pool, name := testdb.New(t)
	work := testdb.Pool(t, name, "aiyori_work")
	for _, sql := range []string{"INSERT INTO audit.audit_log_events (id) VALUES ('x')", "SELECT count(*) FROM audit.audit_log_events"} {
		if _, err := work.Pool().Exec(t.Context(), sql); err == nil {
			t.Errorf("%s as the work login succeeded", sql)
		}
	}
	discard := slog.New(slog.DiscardHandler)
	recorder := Config{}.Recorder(Handover(work, outbox.NewWriter(HandoverTable(work), nil), discard), discard)
	assistant, person, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	run := knownRun{id: uuid.NewV7(), asked: audit.AskedRun{Asker: person, Assistant: assistant, Until: time.Now().Add(time.Hour)}}
	recorder.Record(t.Context(), audit.Entry{Action: audit.AssistantAnswered, Target: "messages/" + run.id.String(), Actor: assistant,
		Details: map[string]string{audit.Run: run.id.String(), "channel": uuid.UUID{}.String(), audit.RequestedBy: other.String()}})
	// A connector's skills import, as skills.Service.Import records it in the work role.
	recorder.Record(t.Context(), audit.Entry{Action: audit.SkillCreated, Target: "skills/1", Actor: person})
	recorder.Record(t.Context(), audit.Entry{Action: audit.SkillReplaced, Target: "skills/2", Actor: person})
	recorder.Record(t.Context(), audit.Entry{Action: audit.ConnectorSkillsImported, Target: "connectors/1", Actor: person})
	recorder.Record(t.Context(), audit.Entry{Action: audit.MemberAdded, Target: "channels/1/members/2", Actor: person}) // none of the work role's

	api, log := toldService(t, pool, outbox.Table(pool))
	api.SetRuns(run)
	kinds := func(context.Context, []uuid.UUID) (map[uuid.UUID]identity.Kind, error) {
		return map[uuid.UUID]identity.Kind{assistant: identity.KindAssistant, person: identity.KindPerson}, nil
	}
	receiver := Receiver{Audits: api, Kinds: kinds, Chained: ChainedIn(pool), Logger: discard}
	handed := handedEntries(t, pool)
	for range 2 { // a second try, as after a lost mark, chains nothing more
		for _, e := range handed {
			if err := receiver.Publish(t.Context(), e); err != nil {
				t.Fatal(err)
			}
		}
	}
	admin := identity.WithPrincipal(t.Context(),
		identity.Principal{UserID: uuid.NewV7(), Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	page, err := api.List(admin, audit.Filter{}, "", 10)
	if err != nil || len(page.Items) != 5 { // the four and the chain key's first use
		t.Fatalf("chained %+v, %v", page.Items, err)
	}
	for _, e := range page.Items[:4] {
		asker := map[audit.Action]string{audit.AssistantAnswered: person.String()}[e.Action] // the run's, not the stated one
		if e.Details[audit.HandedBy] != "work" || e.Details[audit.RequestedBy] != asker || (e.Actor != assistant && e.Actor != uuid.UUID{}) {
			t.Errorf("chained %+v", e)
		}
	}
	if err := log.VerifyChain(t.Context()); err != nil {
		t.Errorf("chain: %v", err)
	}
}

// handedEntries reads the handover outbox as the relay claims it.
func handedEntries(t *testing.T, pool *pgxbackend.Pool) []rhooutbox.Entry {
	t.Helper()
	rows, err := pool.Pool().Query(t.Context(), "SELECT id, payload FROM audit_handover.outbox_entries ORDER BY created_at")
	if err != nil {
		t.Fatal(err)
	}
	var (
		handed []rhooutbox.Entry
		e      rhooutbox.Entry
	)
	if _, err := pgx.ForEachRow(rows, []any{&e.ID, &e.Payload}, func() error { handed = append(handed, e); return nil }); err != nil {
		t.Fatal(err)
	}
	return handed
}

// An entry the work login writes after its last own one, as with its
// rights given back, fails audit-verify.
func TestAuditVerifyShowsALateEntryOfTheWorkLogin(t *testing.T) {
	pool, name := testdb.New(t)
	owner, work := testdb.Pool(t, name, "aiyori_migrate"), testdb.Pool(t, name, "aiyori_work")
	for _, sql := range []string{"GRANT USAGE ON SCHEMA audit TO aiyori_work", "GRANT INSERT ON audit.audit_log_events TO aiyori_work",
		"GRANT USAGE ON SEQUENCE audit.audit_log_events_seq_seq TO aiyori_work"} {
		if _, err := owner.Pool().Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	const late = `INSERT INTO audit.audit_log_events (id, occurred_at, actor, action, status, prev_hmac, hmac)
VALUES ('late', now(), '', 'x', 'success', '\x01', '\x00')`
	if _, err := work.Pool().Exec(t.Context(), late); err != nil {
		t.Fatal(err)
	}
	if n, err := (sqlAudit{db: pool.Pool()}).UnknownWriters(t.Context()); err != nil || n != 1 {
		t.Errorf("audit-verify counts %d entries of unknown writers, %v; want the late one", n, err)
	}
}

// When telling the admins fails, only its savepoint rolls back: the entry
// is kept, the chain verifies, and no event is written.
func TestAFailureToTellTheAdminsKeepsTheEntry(t *testing.T) {
	pool, _ := testdb.New(t)
	admin := insertAdmin(t, pool)
	service, log := toldService(t, pool, outbox.Table(pool, kitoutbox.WithSchema("nowhere")))
	service.Record(t.Context(), audit.Entry{Action: audit.UserDisabled, Target: "users/x"})
	asAdmin := identity.WithPrincipal(t.Context(), identity.Principal{UserID: admin.ID, Role: identity.RoleAdmin, SessionID: uuid.NewV7(), SignedInAt: time.Now()})
	page, err := service.List(asAdmin, audit.Filter{Action: audit.UserDisabled}, "", 10)
	if err != nil || len(page.Items) != 1 {
		t.Errorf("the entry: %+v, %v", page.Items, err)
	}
	if err := log.VerifyChain(t.Context()); err != nil {
		t.Errorf("chain: %v", err)
	}
	if told := toldCount(t, pool, admin.ID); told != 0 {
		t.Errorf("audit.recorded written though telling failed: %d", told)
	}
}

func insertAdmin(t *testing.T, pool *pgxbackend.Pool) identity.User {
	t.Helper()
	admin := identity.User{
		ID: uuid.NewV7(), Kind: identity.KindPerson, Email: "ada@example.org", DisplayName: "Ada",
		Role: identity.RoleAdmin, Handle: make([]byte, 32), CreatedAt: time.Now(),
	}
	if err := identitypostgres.NewStore(pool).InsertUser(t.Context(), admin); err != nil {
		t.Fatal(err)
	}
	return admin
}

// toldService is the audit service on pool whose entries tell the admins
// through an identity store that writes into into, after the chain key's
// rotation marker, which serve writes at start.
func toldService(t *testing.T, pool *pgxbackend.Pool, into rhooutbox.Inserter) (*audit.Service, *kitauditlog.Logger) {
	t.Helper()
	readers := identitypostgres.NewStore(pool, identitypostgres.WithOutbox(outbox.NewWriter(into, nil)))
	cfg := testAuditConfig()
	log := cfg.Log(pool, slog.New(slog.DiscardHandler), readers)
	if err := log.RecordRotation(t.Context()); err != nil {
		t.Fatal(err)
	}
	service, err := cfg.Service(log, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return service, log
}

// toldCount is how many audit.recorded events the outbox holds for the
// account.
func toldCount(t *testing.T, pool *pgxbackend.Pool, account uuid.UUID) int {
	t.Helper()
	var told int
	err := pool.Pool().QueryRow(t.Context(), "SELECT count(*) FROM outbox.outbox_entries WHERE message_type = $1 AND routing_key = $2",
		audit.EventRecorded, identity.UserTopic(account)).Scan(&told)
	if err != nil {
		t.Fatal(err)
	}
	return told
}
