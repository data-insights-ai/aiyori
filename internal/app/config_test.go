// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/bds421/rho-kit/core/v2/redact"

	"github.com/data-insights-ai/aiyori/internal/app/keyring/keyringtest"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
)

func setServeEnv(t *testing.T, overrides map[string]string) {
	t.Helper()
	_, public := keyringtest.X25519PEM(t)
	env := map[string]string{
		"DATABASE_URL":         "host=postgres sslmode=verify-full",
		"REDIS_ADDR":           "redis:6379",
		"REDIS_USERNAME":       "api",
		"REDIS_PASSWORD":       "test-only",
		"ALLOWED_PEERS":        "spiffe://aiyori/web",
		"TRUSTED_PROXIES":      "10.213.10.10/32, fd00:7a1:10::10/128",
		"PUBLIC_URL":           "https://chat.example.org",
		"REALTIME_SIGNING_KEY": "test-only, checked when serve builds the node",
		// Built here, so no key-like literal sits in the repository.
		"STORAGE_ENCRYPTION_KEY": strings.Repeat("0f", 32),
		"INTEGRATION_KEY":        strings.Repeat("1e", 32),
		"STORAGE_DIR":            t.TempDir(),
		"AUDIT_CHAIN_KEY":        strings.Repeat("1e", 32),
		"AUDIT_CURSOR_KEY":       strings.Repeat("2d", 32),
		"AUDIT_RETENTION_KEY":    strings.Repeat("3e", 32),
		"AUDIT_TARGET_KEY":       strings.Repeat("4f", 32),
		"SECRETS_KEK":            strings.Repeat("3c", 32),
		"AI_KEYS_PUBLIC_KEY":     public,
	}
	maps.Copy(env, overrides)
	for k, v := range env {
		t.Setenv(k, v)
	}
}

func TestLoadServeConfig(t *testing.T) {
	setServeEnv(t, nil)
	cfg, err := loadServeConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.redisHost() != "redis" {
		t.Errorf("redis host %q", cfg.redisHost())
	}
	if len(cfg.trustedProxies) != 2 || cfg.trustedProxies[1] != "fd00:7a1:10::10/128" {
		t.Errorf("trusted proxies %v", cfg.trustedProxies)
	}
	if len(cfg.allowedPeers) != 1 || cfg.allowedPeers[0].String() != "spiffe://aiyori/web" {
		t.Errorf("allowed peers %v", cfg.allowedPeers)
	}
	if cfg.audit.Retention != 365*24*time.Hour || len(cfg.trusted) != 2 {
		t.Errorf("audit retention %v, trusted %v", cfg.audit.Retention, cfg.trusted)
	}
	setServeEnv(t, map[string]string{"AUDIT_CHAIN_KEYS_OLDER": strings.Repeat("3c", 32) + "\n" + strings.Repeat("4b", 32) + "\n"})
	if cfg, err = loadServeConfig(); err != nil || len(cfg.audit.ChainKeys) != 3 {
		t.Errorf("older chain keys: %d, %v", len(cfg.audit.ChainKeys), err)
	}
	if cfg.inFlight != limits.DefaultInFlight {
		t.Errorf("in flight %d, want %d", cfg.inFlight, limits.DefaultInFlight)
	}
	want := limits.Transfer{Request: limits.RequestTimeout, Deadline: limits.TransferTimeout,
		Idle: 30 * time.Second, UploadMinRate: 64 << 10, DownloadMinRate: 64 << 10}
	if cfg.storage.Transfers != want {
		t.Errorf("transfer limits %+v, want %+v", cfg.storage.Transfers, want)
	}
}

func TestLoadServeConfigRefusesIncompleteSettings(t *testing.T) {
	cases := map[string]struct {
		env  map[string]string
		want string
	}{
		"no database":           {map[string]string{"DATABASE_URL": ""}, "DATABASE_URL"},
		"bad redis address":     {map[string]string{"REDIS_ADDR": "redis"}, "REDIS_ADDR"},
		"no peers":              {map[string]string{"ALLOWED_PEERS": ""}, "ALLOWED_PEERS"},
		"peer not SPIFFE":       {map[string]string{"ALLOWED_PEERS": "https://web"}, "not a SPIFFE ID"},
		"no public URL":         {map[string]string{"PUBLIC_URL": ""}, "PUBLIC_URL"},
		"no realtime key":       {map[string]string{"REALTIME_SIGNING_KEY": ""}, "REALTIME_SIGNING_KEY"},
		"no storage key":        {map[string]string{"STORAGE_ENCRYPTION_KEY": ""}, "STORAGE_ENCRYPTION_KEY"},
		"short storage key":     {map[string]string{"STORAGE_ENCRYPTION_KEY": "0f0f"}, "STORAGE_ENCRYPTION_KEY"},
		"unknown storage":       {map[string]string{"STORAGE": "ftp"}, "STORAGE must be"},
		"s3 without bucket":     {map[string]string{"STORAGE": "s3", "STORAGE_S3_REGION": "eu-central-1"}, "STORAGE_S3_BUCKET"},
		"bad upload age":        {map[string]string{"UPLOAD_MAX_AGE": "a day"}, "UPLOAD_MAX_AGE"},
		"zero purge":            {map[string]string{"UPLOAD_PURGE_INTERVAL": "0s"}, "UPLOAD_PURGE_INTERVAL"},
		"bad download rate":     {map[string]string{"DOWNLOAD_MIN_RATE": "64KiB"}, "DOWNLOAD_MIN_RATE"},
		"zero upload rate":      {map[string]string{"UPLOAD_MIN_RATE": "0"}, "UPLOAD_MIN_RATE"},
		"no audit chain key":    {map[string]string{"AUDIT_CHAIN_KEY": ""}, "AUDIT_CHAIN_KEY"},
		"short cursor key":      {map[string]string{"AUDIT_CURSOR_KEY": "2d2d"}, "AUDIT_CURSOR_KEY"},
		"no audit target key":   {map[string]string{"AUDIT_TARGET_KEY": ""}, "AUDIT_TARGET_KEY"},
		"short older key":       {map[string]string{"AUDIT_CHAIN_KEYS_OLDER": "1e1e"}, "AUDIT_CHAIN_KEYS_OLDER"},
		"older key repeated":    {map[string]string{"AUDIT_CHAIN_KEYS_OLDER": strings.Repeat("1e", 32)}, "repeats"},
		"short retention":       {map[string]string{"AUDIT_RETENTION_DAYS": "30"}, "AUDIT_RETENTION_DAYS"},
		"short handover grace":  {map[string]string{"AUDIT_HANDOVER_GRACE": "1m"}, "AUDIT_HANDOVER_GRACE"},
		"bad proxy":             {map[string]string{"TRUSTED_PROXIES": "proxy"}, "TRUSTED_PROXIES"},
		"no integration key":    {map[string]string{"INTEGRATION_KEY": ""}, "INTEGRATION_KEY"},
		"short integration key": {map[string]string{"INTEGRATION_KEY": "1e1e"}, "INTEGRATION_KEY"},
		"short retention key":   {map[string]string{"AUDIT_RETENTION_KEY": "3e3e"}, "AUDIT_RETENTION_KEY"},
		"bad run retention":     {map[string]string{"ASSISTANT_RUN_RETENTION": "ten years"}, "ASSISTANT_RUN_RETENTION"},
		"zero sweep":            {map[string]string{"RETENTION_INTERVAL": "0s"}, "RETENTION_INTERVAL"},
		"no secrets key":        {map[string]string{"SECRETS_KEK": ""}, "SECRETS_KEK"},
		"short secrets key":     {map[string]string{"SECRETS_KEK": "2f2f"}, "SECRETS_KEK"},
		"no AI keys key":        {map[string]string{"AI_KEYS_PUBLIC_KEY": ""}, "AI_KEYS_PUBLIC_KEY"},
		"zero announce":         {map[string]string{"NOTIFY_AVAILABILITY_INTERVAL": "0s"}, "NOTIFY_AVAILABILITY_INTERVAL"},
		"zero search timeout":   {map[string]string{"SEARCH_TIMEOUT": "0s"}, "SEARCH_TIMEOUT"},
		"zero searches":         {map[string]string{"SEARCH_MAX_CONCURRENT": "0"}, "SEARCH_MAX_CONCURRENT"},
		"zero in flight":        {map[string]string{"API_MAX_IN_FLIGHT": "0"}, "API_MAX_IN_FLIGHT"},
		"too many in flight":    {map[string]string{"API_MAX_IN_FLIGHT": "10001"}, "API_MAX_IN_FLIGHT"},
	}
	// The safe messages are what rho-kit's app.Main logs of a role's fatal
	// error (error_message); the rest of the text stays redacted.
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			setServeEnv(t, c.env)
			_, err := loadServeConfig()
			if err == nil || !strings.Contains(redact.SafeMessages(err), c.want) {
				t.Errorf("error %v, want its safe messages to mention %q", err, c.want)
			}
		})
	}
}

// PostgreSQL's certificate is verified against the internal CA as it
// rolls over only when the DSN trusts that CA's file.
func TestTheDatabaseTrustsTheRollingCAOnlyByItsFile(t *testing.T) {
	for dsn, want := range map[string]string{
		"host=postgres sslmode=verify-full sslrootcert=/run/certs/ca.crt":         "/run/certs/ca.crt",
		"postgres://u@postgres/aiyori?sslmode=verify-full&sslrootcert=/db/ca.crt": "/db/ca.crt",
		"host=postgres sslmode=verify-full sslrootcert='/run/certs/ca.crt'":       "",
		"host=postgres sslmode=verify-full":                                       "",
	} {
		if got := dsnRootCert(dsn); got != want {
			t.Errorf("%s: %q, want %q", dsn, got, want)
		}
	}
	if databaseRoots("host=postgres sslrootcert=/run/db-ca/ca.crt", "/run/certs/ca.crt", nil) != nil {
		t.Error("a platform's CA is reloaded as the internal one")
	}
}
