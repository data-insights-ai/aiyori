// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/infra/v2/storage"
	"github.com/bds421/rho-kit/infra/v2/storage/encryption"
	"github.com/bds421/rho-kit/infra/v2/storage/membackend"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/deploy/compose/composefile"
	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/app/features"
	"github.com/data-insights-ai/aiyori/internal/app/keyring/keyringtest"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/app/settings"
)

// workEnv is the work role's environment: what Compose gives it, without
// the api's secrets.
func workEnv(t *testing.T, overrides map[string]string) {
	t.Helper()
	private, _ := keyringtest.X25519PEM(t)
	env := map[string]string{
		"DATABASE_URL": "host=postgres sslmode=verify-full", "REDIS_ADDR": "redis:6379", "REDIS_USERNAME": "work", "REDIS_PASSWORD": "test-only",
		"PUBLIC_URL": "https://chat.example.org", "STORAGE_DIR": t.TempDir(),
		"AUDIT_TARGET_KEY": strings.Repeat("1e", 32), "AI_KEYS_PRIVATE_KEY": private,
		"AUDIT_CHAIN_KEY": "", "AUDIT_CURSOR_KEY": "", "AUDIT_CHAIN_KEYS_OLDER": "",
		"REALTIME_SIGNING_KEY": "", "INTEGRATION_KEY": "", "STORAGE_ENCRYPTION_KEY": "", "ALLOWED_PEERS": "",
	}
	maps.Copy(env, overrides)
	for k, v := range env {
		t.Setenv(k, v)
	}
}

func TestTheWorkRoleNeedsNoneOfTheAPIsSecrets(t *testing.T) {
	workEnv(t, nil)
	cfg, err := loadWorkConfig()
	if err != nil {
		t.Fatal(err)
	}
	// No audit key: the api chains what the work role hands over (ADR 0011).
	if cfg.audit.ChainKeys != nil || cfg.audit.CursorKey != nil || cfg.aiKeysKEK == nil {
		t.Errorf("work config %+v", cfg)
	}
}

func TestLoadWorkConfigRefusesIncompleteSettings(t *testing.T) {
	cases := map[string]struct {
		env  map[string]string
		want string
	}{
		"no database":         {map[string]string{"DATABASE_URL": ""}, "DATABASE_URL"},
		"bad redis address":   {map[string]string{"REDIS_ADDR": "redis"}, "REDIS_ADDR"},
		"no public URL":       {map[string]string{"PUBLIC_URL": ""}, "PUBLIC_URL"},
		"no AI keys key":      {map[string]string{"AI_KEYS_PRIVATE_KEY": ""}, "AI_KEYS_PRIVATE_KEY"},
		"no audit target key": {map[string]string{"AUDIT_TARGET_KEY": ""}, "AUDIT_TARGET_KEY"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			workEnv(t, c.env)
			if _, err := loadWorkConfig(); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err %v, want it to name %s", err, c.want)
			}
		})
	}
}

// The work role only purges files: it holds no key that reads them, and
// its store deletes a file the api stored but cannot open it.
func TestTheWorkRoleDeletesFilesItCannotRead(t *testing.T) {
	workEnv(t, nil)
	work, err := loadWorkConfig()
	if err != nil {
		t.Fatal(err)
	}
	if work.storage.Key != nil {
		t.Fatal("the work role holds the storage key")
	}
	setServeEnv(t, map[string]string{"STORAGE_DIR": work.storage.Dir})
	api, err := settings.LoadStorage(settings.StorageKeyed)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := api.BlobStore(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := stored.Put(t.Context(), "attachments/a", strings.NewReader("minutes"), storage.ObjectMeta{}); err != nil {
		t.Fatal(err)
	}
	purge, err := work.storage.BlobStore(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := purge.Get(t.Context(), "attachments/a"); !errors.Is(err, encryption.ErrNoKey) {
		t.Errorf("the work role read a file: %v", err)
	}
	if err := purge.Delete(t.Context(), "attachments/a"); err != nil {
		t.Fatal(err)
	}
	if ok, err := stored.Exists(t.Context(), "attachments/a"); ok || err != nil {
		t.Errorf("the file is still there: %v", err)
	}
}

// composeWorkEnv sets the work role's environment as compose.yaml gives
// it, its variables at their defaults (no sandbox profile, no .env): a
// value of the right form for each secret file, and the storage in a
// directory of the test.
func composeWorkEnv(t *testing.T) {
	t.Helper()
	f, err := composefile.Load("../../deploy/compose/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	private, _ := keyringtest.X25519PEM(t)
	// The former symmetric AI_KEYS_KEK and its older keys still open what
	// they sealed until rekey moved it.
	keys := map[string]string{
		"AUDIT_TARGET_KEY": strings.Repeat("1e", 32), "AI_KEYS_PRIVATE_KEY": private, "AI_KEYS_PRIVATE_KEYS_OLDER": "none",
		"AI_KEYS_KEK": strings.Repeat("4d", 32), "AI_KEYS_KEKS_OLDER": strings.Repeat("5e", 32),
	}
	env := map[string]string{}
	for name, value := range f.Services["work"].Env(func(string) (string, bool) { return "", false }) {
		if secret, ok := strings.CutSuffix(name, "_FILE"); ok && strings.HasPrefix(value, "/run/secrets/") {
			env[secret] = cmp.Or(keys[secret], "test-only")
			continue
		}
		env[name] = value
	}
	env["STORAGE_DIR"] = t.TempDir()
	workEnv(t, env)
}

// The work role builds every module's work and the River client that
// works it, its workers, queues and periodic jobs, in Compose's
// environment, and the client passes what River checks at its start
// until it needs the database, so a role that cannot start fails here,
// not on a host. Nothing connects: the pool and the Redis client dial
// only when used, and the start stops at its first ping.
func TestTheWorkRoleBuildsItsJobs(t *testing.T) {
	composeWorkEnv(t)
	cfg, err := loadWorkConfig()
	if err != nil {
		t.Fatal(err)
	}
	const unreachable = "postgres://work@127.0.0.1:1/aiyori?connect_timeout=1"
	pool, err := pgxbackend.Connect(t.Context(), pgxbackend.Config{DSN: unreachable, AllowPlaintextLoopbackForTests: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	redis := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1"})
	t.Cleanup(func() { _ = redis.Close() })
	newIdentity, _, err := cores.Identity(cfg.publicURL, origin(cfg.publicURL), 0)
	if err != nil {
		t.Fatal(err)
	}
	background := func(string, func(context.Context) error) {}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS13}
	core, chatStore := cfg.core(slog.New(slog.DiscardHandler), pool, redis, membackend.New(), newIdentity, tlsConfig, background)
	jobs, err := startWork(core, chatStore)
	if err != nil {
		t.Fatalf("the work role's jobs: %v", err)
	}
	if err := jobs(t.Context()); err == nil || !strings.Contains(err.Error(), "initial connection to database") {
		t.Errorf("the job client's start: %v, want it to stop only at the database", err)
	}
}

// The work login reaches of the keyed limiters' keys exactly those of the
// limiters the work role counts too (module.Limit.Work): with fewer, its
// limiters would count in each process's memory alone, with more it could
// spend the api's other limits.
func TestTheWorkLoginReachesExactlyTheKeysOfItsLimiters(t *testing.T) {
	script, err := os.ReadFile("../../deploy/compose/secrets.sh")
	if err != nil {
		t.Fatal(err)
	}
	var granted []string
	for line := range strings.Lines(string(script)) {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "user" || fields[1] != "work" {
			continue
		}
		for _, rule := range fields[2:] {
			if key, ok := strings.CutPrefix(rule, "~ratelimit:"); ok {
				granted = append(granted, "ratelimit:"+key)
			}
		}
	}
	want := limits.WorkKeys(features.List())
	slices.Sort(granted)
	slices.Sort(want)
	if len(want) == 0 || !slices.Equal(granted, want) {
		t.Errorf("the work login reaches the limiters' keys %v, want %v", granted, want)
	}
}
