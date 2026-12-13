// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

//go:build integration

package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	kitpostgres "github.com/bds421/rho-kit/app/postgres/v2"
	kitredis "github.com/bds421/rho-kit/app/redis/v2"
	kitapp "github.com/bds421/rho-kit/app/v2"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/observability/v2/health"
	goredis "github.com/redis/go-redis/v9"
)

// OutageWait is how long the outage test waits for a service to come
// back and for readiness to follow it.
var OutageWait = 60 * time.Second

// An instance that loses PostgreSQL or Redis reports not ready, and once
// the service is back its pool reconnects without a restart and it is
// ready again. The test starts both in containers of its own (a Compose
// project of dev/test-services.yaml on free ports), so stopping them
// disturbs no other test; the readiness is rho-kit's, on the critical
// health checks of the modules serve and work start with.
func TestReadinessAndConnectionsFollowAnOutageOfPostgresAndRedis(t *testing.T) {
	s := ownServices(t)
	db := kitpostgres.Module(pgxbackend.Config{DSN: s.postgresDSN(), AllowPlaintextLoopbackForTests: true})
	rd := kitredis.Module(&goredis.Options{Addr: s.redisAddr()})
	mc, err := kitapp.TestModuleContext(db, rd)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []kitapp.Module{db, rd} {
		if err := m.Init(t.Context(), mc); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = m.Stop(context.Background()) })
	}
	infra := kitapp.TestInfrastructure()
	db.Populate(&infra)
	rd.Populate(&infra)
	pool, redis := kitpostgres.Pool(infra), kitredis.Connection(infra).Client()
	checks := append(db.HealthChecks(), rd.HealthChecks()...)
	checker := &health.Checker{CacheTTL: time.Nanosecond, Checks: checks}
	readiness := health.Readiness(checker)
	ready := func(want int) func(context.Context) bool {
		return func(ctx context.Context) bool {
			rec := httptest.NewRecorder()
			readiness.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/ready", nil))
			return rec.Code == want
		}
	}
	works := func(ctx context.Context) bool {
		var one int
		return pool.Pool().QueryRow(ctx, "SELECT 1").Scan(&one) == nil && redis.Ping(ctx).Err() == nil
	}
	await(t, "ready at the start", ready(http.StatusOK), works)
	for _, service := range []string{"postgres", "redis"} {
		s.compose(t, "stop", service)
		await(t, "not ready without "+service, ready(http.StatusServiceUnavailable), func(ctx context.Context) bool { return !works(ctx) })
		s.compose(t, "up", "--detach", "--wait", service)
		await(t, "ready again with "+service, ready(http.StatusOK), works)
	}
}

// await polls until every condition holds, failing the test after
// OutageWait.
func await(t *testing.T, what string, conditions ...func(context.Context) bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), OutageWait)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		held := true
		for _, c := range conditions {
			held = held && c(ctx)
		}
		if held {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("not %s within %v", what, OutageWait)
		case <-tick.C:
		}
	}
}

// outageServices is a Compose project of PostgreSQL and Redis of the test's own.
type outageServices struct {
	project                 string
	postgresPort, redisPort int
}

// outagePrefix names the test's Compose projects: the prefix, the start
// in Unix seconds and a random part. make test-services-down removes them
// all.
const outagePrefix = "aiyori-outage-"

// staleOutage is the age past which a project is a leftover of a run that
// was killed before its cleanup: no run takes longer than
// make test-integration's timeout.
const staleOutage = 15 * time.Minute

func ownServices(t *testing.T) *outageServices {
	t.Helper()
	removeStaleOutages(t)
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	project := fmt.Sprintf("%s%d-%s", outagePrefix, time.Now().Unix(), hex.EncodeToString(b))
	s := &outageServices{project: project, postgresPort: freePort(t), redisPort: freePort(t)}
	t.Cleanup(func() { s.compose(t, "down", "--volumes") })
	s.compose(t, "up", "--detach", "--wait", "postgres", "redis")
	return s
}

func (s *outageServices) postgresDSN() string {
	return fmt.Sprintf("host=127.0.0.1 port=%d user=postgres dbname=postgres sslmode=disable", s.postgresPort)
}

func (s *outageServices) redisAddr() string {
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(s.redisPort))
}

// compose runs docker compose on the project; its ports stay the same
// across a stop and an up.
func (s *outageServices) compose(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "docker", append([]string{"compose", "-f", "../../dev/test-services.yaml", "-p", s.project}, args...)...)
	cmd.Env = append(os.Environ(), "TEST_POSTGRES_PORT="+strconv.Itoa(s.postgresPort), "TEST_REDIS_PORT="+strconv.Itoa(s.redisPort))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("docker compose %v: %v\n%s", args, err, out)
	}
}

// freePort is a loopback port free at the moment.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

// removeStaleOutages removes the projects of runs that started more than
// staleOutage ago and were killed before their cleanup; a project of a
// run beside this one is younger and stays.
func removeStaleOutages(t *testing.T) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "docker", "compose", "ls", "--all", "--quiet", "--filter", "name="+outagePrefix).Output()
	if err != nil {
		t.Fatalf("docker compose ls: %v", err)
	}
	for project := range strings.FieldsSeq(string(out)) {
		started, _, _ := strings.Cut(strings.TrimPrefix(project, outagePrefix), "-")
		at, err := strconv.ParseInt(started, 10, 64)
		if err == nil && time.Since(time.Unix(at, 0)) < staleOutage {
			continue
		}
		(&outageServices{project: project}).compose(t, "down", "--volumes")
	}
}
