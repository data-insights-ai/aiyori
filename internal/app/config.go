// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package app

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/core/v2/safecast"
	"github.com/bds421/rho-kit/crypto/v2/envelope"
	"github.com/bds421/rho-kit/httpx/v2/middleware/clientip"
	pgxbackend "github.com/bds421/rho-kit/infra/sqldb/pgx/v2"
	"github.com/bds421/rho-kit/security/v2/netutil"

	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/app/limits"
	"github.com/data-insights-ai/aiyori/internal/app/settings"
	chatpostgres "github.com/data-insights-ai/aiyori/internal/chat/postgres"
	"github.com/data-insights-ai/aiyori/internal/chat/search"
	"github.com/data-insights-ai/aiyori/internal/module"

	"github.com/data-insights-ai/aiyori/internal/egress"
)

// serveConfig is what the serve role reads from its environment beyond
// rho-kit's base configuration (SERVER_PORT, TLS_CA_CERT, TLS_CERT,
// TLS_KEY, LOG_LEVEL). Secrets may come from a file: NAME_FILE.
type serveConfig struct {
	databaseURL string
	// databaseConns is the size of the requests' pool (DATABASE_MAX_CONNS,
	// DefaultDatabaseConns); the relay has its own (relayConns).
	databaseConns int32
	// inFlight is how many ordinary requests run at once
	// (API_MAX_IN_FLIGHT, limits.DefaultInFlight).
	inFlight int
	// publicURL is where people open Aiyori (the web proxy's name).
	publicURL *url.URL

	redisAddr     string
	redisUsername string
	redisPassword string

	// realtimeSigningKey signs the realtime connection tokens (PKCS #8
	// PEM, P-256).
	realtimeSigningKey []byte

	// integrationKey derives the signing secrets of webhooks, slash
	// commands and shared channels (32 bytes, hex); the modules get only
	// secretOf.
	integrationKey []byte

	// allowedPeers are the SPIFFE IDs that may call the public port; in
	// Compose that is only the web proxy.
	allowedPeers []*url.URL
	// trustedProxies are the networks whose X-Forwarded-For the rate
	// limiter believes.
	trustedProxies []string
	// trusted are trustedProxies parsed, for the client address the audit
	// log records.
	trusted []*net.IPNet

	storage   settings.Storage
	notify    settings.Notify
	retention settings.Retention
	signOn    settings.SignOn
	audit     auditing.Config

	// demo is demo mode (DEMO_MODE), off by default.
	demo settings.Demo
	// kek wraps the data key of each sign-on client secret and of the GIF
	// provider's key (SECRETS_KEK).
	kek envelope.KEK
	// aiKeysKEK seals the AI provider keys and the remote connectors'
	// tokens with the AI keys' public key (AI_KEYS_PUBLIC_KEY) and opens
	// none: only the work role holds the private key (docs/explanation/assistants.md#who-pays).
	aiKeysKEK envelope.KEK

	// searchTimeout bounds one search in the database (SEARCH_TIMEOUT),
	// maxSearches how many run at once (SEARCH_MAX_CONCURRENT).
	searchTimeout time.Duration
	maxSearches   int

	telemetry settings.Telemetry
	switches  switchSettings
}

func loadServeConfig() (serveConfig, error) {
	c := serveConfig{
		databaseURL:        config.MustGetSecret("DATABASE_URL", ""),
		redisAddr:          config.Get("REDIS_ADDR", ""),
		redisUsername:      config.Get("REDIS_USERNAME", ""),
		redisPassword:      config.MustGetSecret("REDIS_PASSWORD", ""),
		realtimeSigningKey: []byte(config.MustGetSecret("REALTIME_SIGNING_KEY", "")),
		trustedProxies:     list(config.Get("TRUSTED_PROXIES", "")),
	}
	storage, err := settings.LoadStorage(settings.StorageKeyed)
	c.storage = storage
	errs := []error{err}
	c.searchTimeout, c.maxSearches = settings.Duration("SEARCH_TIMEOUT", chatpostgres.DefaultSearchTimeout, &errs),
		settings.Count("SEARCH_MAX_CONCURRENT", search.DefaultMaxSearches, &errs)
	c.databaseConns, c.inFlight, c.switches = databaseConns(&errs), inFlight(&errs), loadSwitchSettings(&errs)
	c.audit, err = auditing.LoadConfig()
	errs = append(errs, err)
	if c.trusted, err = clientip.ParseTrustedProxiesStrict(c.trustedProxies); err != nil {
		errs = append(errs, redact.WrapSafe("TRUSTED_PROXIES", err))
	}
	c.demo = settings.LoadDemo(c.storage, &c.audit, &errs)
	c.kek = settings.LoadKEK(settings.SecretsKEK, &errs)
	c.aiKeysKEK = settings.LoadAIKeysSealer(&errs)
	auditing.RequireTargetKey(&errs)
	c.notify = settings.LoadNotify(&errs)
	c.retention = settings.LoadRetention(&errs)
	c.signOn = settings.LoadSignOn(&errs)
	c.telemetry = settings.LoadTelemetry(&errs)
	if c.databaseURL == "" {
		errs = append(errs, redact.Safe("DATABASE_URL is required"))
	}
	if len(c.realtimeSigningKey) == 0 {
		errs = append(errs, redact.Safe("REALTIME_SIGNING_KEY is required"))
	}
	c.integrationKey = loadIntegrationKey(&errs)
	public, err := parsePublicURL(config.Get("PUBLIC_URL", ""))
	if err != nil {
		errs = append(errs, err)
	}
	c.publicURL = public
	if _, _, err := net.SplitHostPort(c.redisAddr); err != nil {
		errs = append(errs, redact.WrapSafe("REDIS_ADDR must be host:port", err))
	}
	for i, raw := range list(config.Get("ALLOWED_PEERS", "")) {
		id, err := url.Parse(raw)
		if err != nil || id.Scheme != "spiffe" || id.Host == "" {
			errs = append(errs, redact.Safef("ALLOWED_PEERS: item %d is not a SPIFFE ID", i+1))
			continue
		}
		c.allowedPeers = append(c.allowedPeers, id)
	}
	if len(c.allowedPeers) == 0 {
		errs = append(errs, redact.Safe("ALLOWED_PEERS needs at least one SPIFFE ID"))
	}
	return c, errors.Join(errs...)
}

func (c serveConfig) redisHost() string {
	host, _, _ := net.SplitHostPort(c.redisAddr)
	return host
}

func list(value string) []string { return module.List(value) }

// parsePublicURL accepts an https origin without path, query or fragment:
// it is the WebAuthn relying party and the Origin every change must carry.
func parsePublicURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		// The value stays out: an error marked safe names no URL.
		return nil, redact.Safe("PUBLIC_URL must be an https origin such as https://chat.example.org, without user, path, query or fragment")
	}
	u.Path = ""
	if u.Port() == "443" {
		u.Host = u.Hostname()
	}
	return u, nil
}

// origin is the URL as a browser sends it in the Origin header.
func origin(u *url.URL) string { return u.Scheme + "://" + u.Host }

// secretOf derives a signing secret from INTEGRATION_KEY and a salt
// (module.Core.SecretOf): the one derivation of every module's secrets.
func (cfg serveConfig) secretOf(salt []byte) string { return egress.SecretOf(cfg.integrationKey, salt) }

// DefaultDatabaseConns is the size of the requests' pool unless
// DATABASE_MAX_CONNS says otherwise. By Little's law the connections in
// use are the rate at which requests take one times how long each holds
// it: 1,000 people online took 20,500 a second for 0.5 to 0.9 ms each, 11
// to 18 at once, on an api replica of the load test (deploy/OPERATIONS.md,
// Sizing). 30 leaves room for bursts; more only queue inside PostgreSQL,
// which runs as many queries at once as it has cores.
const DefaultDatabaseConns = 30

// maxDatabaseConns bounds DATABASE_MAX_CONNS: PostgreSQL's
// max_connections is shared by every replica of every role
// (deploy/OPERATIONS.md, Sizing).
const maxDatabaseConns = 500

// databaseConns reads DATABASE_MAX_CONNS.
func databaseConns(errs *[]error) int32 {
	n := settings.Count("DATABASE_MAX_CONNS", DefaultDatabaseConns, errs)
	if n > maxDatabaseConns {
		*errs = append(*errs, redact.Safef("DATABASE_MAX_CONNS must be at most %d", maxDatabaseConns))
		return DefaultDatabaseConns
	}
	return safecast.IntToInt32(n)
}

// inFlight reads API_MAX_IN_FLIGHT.
func inFlight(errs *[]error) int {
	n := settings.Count("API_MAX_IN_FLIGHT", limits.DefaultInFlight, errs)
	if n > limits.MaxInFlight {
		*errs = append(*errs, redact.Safef("API_MAX_IN_FLIGHT must be at most %d", limits.MaxInFlight))
		return limits.DefaultInFlight
	}
	return n
}

// database is the configuration of the requests' pool, presenting the
// certificate cert gives and verifying the server against roots; the relay's pool is the same at its own size
// (relayDatabase).
func (c serveConfig) database(cert func() (*tls.Certificate, error), roots func() (*x509.CertPool, error)) pgxbackend.Config {
	return pgxbackend.Config{DSN: c.databaseURL, ClientCertificate: cert, RootCAs: roots, AfterEndTimeout: auditing.AfterEndTimeout, MaxConns: c.databaseConns}
}

// databaseCertificate is the certificate a workload presents to
// PostgreSQL: its workload certificate, or, on a cluster that many
// instances share, the one the platform's issuer signed
// (DATABASE_TLS_CERT and DATABASE_TLS_KEY, ADR 0034), so the cluster
// trusts no instance's own CA. Both are read again as they are renewed;
// release closes the second source.
func databaseCertificate(workload *netutil.FilesCertificateSource, tlsConfig netutil.TLSConfig,
	opts ...netutil.FilesCertificateSourceOption) (cert func() (*tls.Certificate, error), release func() error, err error) {
	path, key := config.Get("DATABASE_TLS_CERT", ""), config.Get("DATABASE_TLS_KEY", "")
	if path == "" && key == "" {
		return workload.ClientCertificate, func() error { return nil }, nil
	}
	if path == "" || key == "" {
		return nil, nil, redact.Safe("DATABASE_TLS_CERT and DATABASE_TLS_KEY are set together")
	}
	source, err := netutil.NewFilesCertificateSource(netutil.TLSConfig{CACert: tlsConfig.CACert, Cert: path, Key: key}, opts...)
	if err != nil {
		return nil, nil, redact.WrapSafe("database certificate (DATABASE_TLS_CERT, DATABASE_TLS_KEY)", err)
	}
	return source.ClientCertificate, source.Close, nil
}

// roleCertificates are a role's certificates, each read again as it is
// renewed: its workload certificate, the internal port's TLS on it, and
// the one it presents to PostgreSQL (databaseCertificate). close releases
// them.
type roleCertificates struct {
	workload *netutil.FilesCertificateSource
	internal *tls.Config
	database func() (*tls.Certificate, error)
	// roots verifies PostgreSQL's certificate (databaseRoots).
	roots func() (*x509.CertPool, error)
	close func() error
}

func loadRoleCertificates(tlsConfig netutil.TLSConfig, logger *slog.Logger) (roleCertificates, error) {
	opts := []netutil.FilesCertificateSourceOption{netutil.WithReloadInterval(certificateReload), netutil.WithReloadLogger(logger)}
	workload, err := netutil.NewFilesCertificateSource(tlsConfig, opts...)
	if err != nil {
		return roleCertificates{}, redact.WrapSafe("workload certificate (TLS_CA_CERT, TLS_CERT, TLS_KEY)", err)
	}
	// The internal port reports when this certificate and its CA end
	// (CertificateExpiring).
	if _, err := netutil.NewCertificateMetricsCollector(workload, "workload"); err != nil {
		return roleCertificates{}, errors.Join(err, workload.Close())
	}
	monitors, err := monitorCAs()
	if err != nil {
		return roleCertificates{}, errors.Join(err, workload.Close())
	}
	internal, err := internalTLS(workload, monitors)
	if err != nil {
		return roleCertificates{}, errors.Join(err, workload.Close())
	}
	database, release, err := databaseCertificate(workload, tlsConfig, opts...)
	if err != nil {
		return roleCertificates{}, errors.Join(err, workload.Close())
	}
	return roleCertificates{workload: workload, internal: internal, database: database,
		roots: databaseRoots(config.MustGetSecret("DATABASE_URL", ""), tlsConfig.CACert, workload),
		close: func() error { return errors.Join(release(), workload.Close()) }}, nil
}

// monitorCAs is the CA of the platform's Prometheus (MONITOR_CA_CERT), on
// a platform whose central monitoring scrapes the instance (ADR 0034);
// nil without it. It is read at the start: the platform's CA changes with
// a deploy.
func monitorCAs() ([]*x509.Certificate, error) {
	path := config.Get("MONITOR_CA_CERT", "")
	if path == "" {
		return nil, nil
	}
	rest, err := os.ReadFile(path) //nolint:gosec // the operator's path
	if err != nil {
		return nil, redact.WrapSafe("MONITOR_CA_CERT", err)
	}
	var cas []*x509.Certificate
	for block, r := pem.Decode(rest); block != nil; block, r = pem.Decode(r) {
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, redact.WrapSafe("MONITOR_CA_CERT", err)
		}
		cas = append(cas, c)
	}
	if len(cas) == 0 {
		return nil, redact.Safe("MONITOR_CA_CERT holds no certificate")
	}
	return cas, nil
}

// databaseRoots is the pool PostgreSQL's certificate is verified against
// on every handshake: the workload source's CA bundle, read again as the
// internal CA rolls over (ADR 0004), when the DSN's sslrootcert is that
// file; nil otherwise, as a platform's CA (ADR 0034) changes with a
// deploy, and then sslrootcert is read at the start.
func databaseRoots(dsn, caFile string, workload *netutil.FilesCertificateSource) func() (*x509.CertPool, error) {
	if caFile == "" || dsnRootCert(dsn) != caFile {
		return nil
	}
	return workload.CAs
}

// dsnRootCert is the sslrootcert a DSN names, in URL or keyword form;
// empty for none or a quoted keyword value, which then is not reloaded.
func dsnRootCert(dsn string) string {
	if u, err := url.Parse(dsn); err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") {
		return u.Query().Get("sslrootcert")
	}
	for field := range strings.FieldsSeq(dsn) {
		if v, ok := strings.CutPrefix(field, "sslrootcert="); ok && !strings.HasPrefix(v, "'") {
			return v
		}
	}
	return ""
}

// loadIntegrationKey reads INTEGRATION_KEY, from which the api derives its
// signing secrets (secretOf).
func loadIntegrationKey(errs *[]error) []byte {
	key, err := hex.DecodeString(config.MustGetSecret("INTEGRATION_KEY", ""))
	if err != nil || len(key) < egress.MinKeyLength {
		*errs = append(*errs, redact.Safef("INTEGRATION_KEY must be at least %d bytes as hex", egress.MinKeyLength))
	}
	return key
}
