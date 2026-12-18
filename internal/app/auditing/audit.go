// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package auditing configures the audit log for the composition root: its
// chain, cursor and retention keys from the environment, the log on the
// api's database, and the roles that verify, cut and prune its chain. It
// lives apart from internal/audit, which defines what is recorded, so that
// core stays free of keys and database wiring.
package auditing

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/contextutil"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/httpx/v2/middleware/clientip"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	kitauditpostgres "github.com/bds421/rho-kit/observability/auditlog/postgres/v2"
	kitauditlog "github.com/bds421/rho-kit/observability/v2/auditlog"
	"github.com/bds421/rho-kit/observability/v2/promutil"
	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/data-insights-ai/aiyori/internal/app/keyring"
	"github.com/data-insights-ai/aiyori/internal/app/migrations"
	"github.com/data-insights-ai/aiyori/internal/audit"
	"github.com/data-insights-ai/aiyori/internal/identity"
	identitypostgres "github.com/data-insights-ai/aiyori/internal/identity/postgres"
)

// Config is what the audit log needs: the keys of its HMAC chain,
// the key that signs its page cursors, the key that seals the record of
// what retention removed, and how long it keeps entries.
type Config struct {
	// chainKeys are newest first: the first seals new entries, the older
	// ones only verify the entries they sealed (deploy/OPERATIONS.md).
	ChainKeys    []kitauditlog.ChainKey
	CursorKey    []byte
	RetentionKey []byte
	Retention    time.Duration
	// discard keeps no entries: demo mode (DEMO_MODE).
	Discard bool
	// HandoverGrace is how long after its run's grant ended the api takes
	// an entry of the run from the work role as the run's
	// (AUDIT_HANDOVER_GRACE; Receiver.Grace).
	HandoverGrace time.Duration
}

// The bounds of AUDIT_HANDOVER_GRACE: at least the audit relay's retries
// of an entry (HandoverAttempts, about 14 minutes), so a retried entry
// stays its run's.
const (
	DefaultHandoverGrace = 30 * time.Minute
	MinHandoverGrace     = 15 * time.Minute
)

// LoadConfig reads the audit log's keys and bounds from the environment
// (AUDIT_*) and names every missing or malformed one in its error, so a
// role does not start with an audit log it cannot seal or verify.
func LoadConfig() (Config, error) {
	var errs []error
	c := Config{
		ChainKeys:    []kitauditlog.ChainKey{ChainKey(hexKey("AUDIT_CHAIN_KEY", config.MustGetSecret("AUDIT_CHAIN_KEY", ""), &errs))},
		CursorKey:    hexKey("AUDIT_CURSOR_KEY", config.MustGetSecret("AUDIT_CURSOR_KEY", ""), &errs),
		RetentionKey: hexKey("AUDIT_RETENTION_KEY", config.MustGetSecret("AUDIT_RETENTION_KEY", ""), &errs),
		Retention:    audit.DefaultRetention, HandoverGrace: DefaultHandoverGrace,
	}
	if raw := config.Get("AUDIT_HANDOVER_GRACE", ""); raw != "" {
		grace, err := time.ParseDuration(raw)
		c.HandoverGrace = grace
		if err != nil || grace < MinHandoverGrace {
			errs = append(errs, redact.Safef("AUDIT_HANDOVER_GRACE must be a duration of at least %s, got %q", MinHandoverGrace, raw))
		}
	}
	older, err := keyring.Older("AUDIT_CHAIN_KEYS_OLDER", config.MustGetSecret("AUDIT_CHAIN_KEYS_OLDER", ""))
	errs = append(errs, err)
	for _, key := range older {
		c.ChainKeys = append(c.ChainKeys, ChainKey(key))
	}
	seen := map[string]bool{}
	for _, k := range c.ChainKeys {
		if seen[k.ID] {
			errs = append(errs, redact.Safe("AUDIT_CHAIN_KEYS_OLDER repeats a chain key"))
		}
		seen[k.ID] = true
	}
	if raw := config.Get("AUDIT_RETENTION_DAYS", ""); raw != "" {
		days, err := strconv.Atoi(raw)
		c.Retention = time.Duration(days) * 24 * time.Hour
		if err != nil || audit.CheckRetention(c.Retention) != nil {
			errs = append(errs, redact.Safef("AUDIT_RETENTION_DAYS must be a number of days, at least %d, got %q", int(audit.MinRetention.Hours()/24), raw))
		}
	}
	return c, errors.Join(errs...)
}

// hexKey reads a 32-byte secret given as 64 hexadecimal digits
// (keyring.Hex), collecting its error.
func hexKey(name, value string, errs *[]error) []byte {
	key, err := keyring.Hex(name, value)
	if err != nil {
		*errs = append(*errs, err)
		return make([]byte, 32) // the error stops the start; the kit wants a key
	}
	return key
}

// ChainKey names a chain key by a hash of it (keyring.ID).
func ChainKey(key []byte) kitauditlog.ChainKey {
	return kitauditlog.ChainKey{ID: keyring.ID("k", key), Key: key}
}

// Log is rho-kit's audit log on its PostgreSQL store, in the audit schema
// (internal/app/migrations), sealing with the newest chain key. With
// readers, identity's store with an outbox, each entry tells the admins in
// its own transaction (TellAdmins); the operator's commands have no outbox
// and pass nil.
func (c Config) Log(pool *pgxbackend.Pool, logger *slog.Logger, readers *identitypostgres.Store) *kitauditlog.Logger {
	opts := []kitauditpostgres.Option{kitauditpostgres.WithSchema(migrations.AuditSchema)}
	if readers != nil {
		opts = append(opts, kitauditpostgres.WithAppendHook(TellAdmins(readers, logger)))
	}
	return c.LogOn(kitauditpostgres.New(pool.Pool(), opts...), logger)
}

// LogOn is the audit log on store. Every entry it could not append is
// counted on DroppedEntries.
func (c Config) LogOn(store kitauditlog.Store, logger *slog.Logger) *kitauditlog.Logger {
	return kitauditlog.New(store,
		kitauditlog.WithChainKeys(c.ChainKeys[0], c.ChainKeys[1:]...), kitauditlog.WithCursorKey(c.CursorKey), kitauditlog.WithLogger(logger),
		kitauditlog.WithDroppedCounter(DroppedEntries()))
}

// DroppedEntries counts the audit entries the log could not append, on
// the default registry the internal port serves to Prometheus
// (AuditEntryDropped in deploy/compose/prometheus/rules.yml). An entry
// appended after its transaction ended fails no caller, so this is how a
// lost one is seen.
func DroppedEntries() prometheus.Counter {
	return promutil.MustRegisterOrGet(prometheus.DefaultRegisterer, prometheus.NewCounter(prometheus.CounterOpts{
		Name: "aiyori_audit_entries_dropped_total",
		Help: "Audit entries the log could not append.",
	}))
}

// AfterEndTimeout bounds the work rho-kit's pool runs after a transaction
// ends: an audit entry appended or handed over after it (a refusal, a
// failure) waits for the chain's lock behind other appends, and one that
// runs out is dropped. Every process that builds a pool sets it.
const AfterEndTimeout = 30 * time.Second

// Service builds the audit service on log. The first entry under a new
// chain key is rho-kit's rotation marker; serve writes it at start
// (RecordRotation), so verification knows where the key begins.
func (c Config) Service(log *kitauditlog.Logger, logger *slog.Logger) (*audit.Service, error) {
	return audit.NewService(log, audit.Settings{Retention: c.Retention, Discard: c.Discard}, RequireAuditor, logger)
}

// Recorder is the audit service of the work role, which holds no chain
// key: it hands each entry over (Handover) and reads none.
func (c Config) Recorder(hand func(context.Context, audit.Handed) error, logger *slog.Logger) *audit.Service {
	return audit.NewRecorder(hand, audit.Settings{Discard: c.Discard}, logger)
}

// RequireAuditor lets admins read the audit log: ActsAsAdmin, so an
// admin's key needs audit:admin-read and a key limited to channels, whose
// entries would name every other channel, is refused.
func RequireAuditor(ctx context.Context) error {
	p, err := identity.PrincipalFrom(ctx)
	if err != nil {
		return err
	}
	if !p.ActsAsAdmin() {
		return identity.ErrForbidden
	}
	return nil
}

// WithRequest gives every request the audit log's view of it: its request
// id and the client's address behind the trusted proxies.
func WithRequest(trusted []*net.IPNet) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := audit.WithRequest(r.Context(), audit.Request{
				ID: contextutil.RequestID(r.Context()), IP: clientip.ClientIPWithTrustedProxies(r, trusted),
			})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// TellAdmins tells each enabled admin, who reads the log, of a new entry
// (audit.EventRecorded) in the transaction that appends it, so the event
// commits with the entry. It writes in a savepoint: a failure only leaves
// an open log page to its next refetch, so it is logged and the entry is
// kept. readers' outbox notifies the api's relay (notifyingOutbox), which
// did not commit the entry.
func TellAdmins(readers *identitypostgres.Store, logger *slog.Logger) kitauditpostgres.AppendHook {
	return func(ctx context.Context, tx pgx.Tx, _ kitauditlog.Event) error {
		err := readers.InTx(pgxbackend.WithTx(ctx, tx), func(ctx context.Context, tx identity.Store) error {
			return identity.EmitToAdmins(ctx, tx, audit.EventRecorded)
		})
		if err != nil {
			logger.WarnContext(ctx, "audit: tell the admins of an entry", slog.Any("error", err))
		}
		return nil
	}
}

// RequireTargetKey checks AUDIT_TARGET_KEY, which the assistant module
// reads to name workspace paths in the audit log (runs.AuditTarget): the
// api and the work role must both hold it, or they name one path apart.
// The module reads it optionally, so tests run without it; the roles
// start only with it.
func RequireTargetKey(errs *[]error) {
	hexKey("AUDIT_TARGET_KEY", config.MustGetSecret("AUDIT_TARGET_KEY", ""), errs)
}
