// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package reset is the demo module's role, aiyori demo: it has the core
// empty the demo instance and mint the personas' keys, then seeds the
// instance through the public API with them and has the keys deleted.
package reset

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/bds421/rho-kit/core/v2/redact"
	"github.com/bds421/rho-kit/resilience/v2/retry"

	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/identity/visitors"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/demo"
	"github.com/data-insights-ai/aiyori/internal/modules/demo/internal/seed"
)

// The seed's bounds: one attempt's calls, how often it is tried while the
// api is not ready, the first wait between attempts (it doubles), and how
// long the personas' keys would work should deleting them fail.
const (
	seedTimeout  = 5 * time.Minute
	seedAttempts = 4
	seedBackoff  = 15 * time.Second
	keyLifetime  = seedAttempts * (seedTimeout + 8*seedBackoff)
)

// Role is what one reset needs: the core's operations, the seed's
// language and how the seed reaches the public API.
type Role struct {
	core     module.CommandCore
	language string
	client   *http.Client
	// backoff is the first wait before the seed is tried again.
	backoff time.Duration
}

// New checks that the instance is a demo and builds the seed's client
// from s; the roots are the system's authorities and s.APICAFile.
func New(core module.CommandCore, s demo.Settings) (*Role, error) {
	if core.Demo == nil {
		return nil, redact.Safe("the demo role resets and seeds a demo instance only: set DEMO_MODE=true")
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		roots = x509.NewCertPool()
	}
	if s.APICAFile != "" {
		// Empty with a public certificate: the system's authorities suffice.
		pem, err := os.ReadFile(s.APICAFile)
		if err != nil || (len(pem) > 0 && !roots.AppendCertsFromPEM(pem)) {
			return nil, errors.Join(redact.Safe("DEMO_API_CA_FILE: no certificate read from the file"), err)
		}
	}
	return &Role{core: core, language: core.Demo.Language, client: httpClient(roots, s.APIAddr), backoff: seedBackoff}, nil
}

// httpClient calls the public API, at addr when set, verifying the public
// host's certificate.
func httpClient(roots *x509.CertPool, addr string) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := &http.Transport{
		TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2: true,
		DialContext: func(ctx context.Context, network, to string) (net.Conn, error) {
			if addr != "" {
				to = addr
			}
			return dialer.DialContext(ctx, network, to)
		},
	}
	return &http.Client{Transport: transport, Timeout: time.Minute}
}

// Run resets the demo instance to its seed: once and then returns with
// -every 0 (the default, make demo-reset), or every that often, waiting
// one interval before the first (the demo service).
func (r *Role) Run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("demo", flag.ContinueOnError)
	every := flags.Duration("every", 0, "reset this often; 0 resets once")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *every <= 0 {
		return r.Once(ctx)
	}
	ticker := time.NewTicker(*every)
	defer ticker.Stop()
	for range ticker.C {
		// A failed round is logged; the next one tries again.
		if err := r.Once(ctx); err != nil {
			r.core.Logger.Error("demo reset failed", slog.Any("error", err))
		}
	}
	return nil
}

// Once empties the demo, mints the personas' keys, seeds the instance
// through the public API with them, trying again a few times while the
// api is not ready, and deletes the keys.
func (r *Role) Once(ctx context.Context) (err error) {
	if err := r.core.ResetDemo(ctx); err != nil {
		return err
	}
	r.core.Logger.Info("demo reset", slog.String("language", r.language))
	creds, done, err := r.core.PersonaKeys(ctx, time.Now().Add(keyLifetime))
	if err != nil {
		return fmt.Errorf("demo reset: persona keys: %w", err)
	}
	defer func() { err = errors.Join(err, done(context.WithoutCancel(ctx))) }()
	people := persons(creds)
	failed := func(err error) { r.core.Logger.Warn("demo seed failed; trying again", slog.Any("error", err)) }
	err = retry.DoWith(ctx, retries(seedAttempts, r.backoff, failed), func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, seedTimeout)
		defer cancel()
		return seed.Seed(ctx, r.client, r.core.PublicURL, r.language, people)
	})
	if err != nil {
		return fmt.Errorf("demo seed: %w", err)
	}
	r.core.Logger.Info("demo seeded")
	return nil
}

// persons are the seed's personas with this run's keys.
func persons(creds []visitors.DemoCredential) []seed.Person {
	people := make([]seed.Person, len(creds))
	for i, cr := range creds {
		people[i] = seed.Person{ID: cr.Persona.ID, Admin: cr.Persona.Role == identity.RoleAdmin, Token: cr.Token}
	}
	return people
}

// retries is how the seed is tried: up to attempts times, waiting backoff,
// then twice that, between them, without jitter; failed tells of each
// failure that is tried again. Every error is tried again (no RetryIf):
// while the api starts, any call may fail, and the attempts bound the wait.
func retries(attempts int, backoff time.Duration, failed func(error)) retry.Policy {
	return retry.Policy{
		MaxRetries: attempts - 1, BaseDelay: backoff, MaxDelay: backoff << max(attempts-2, 0), Factor: 2,
		OnRetry: func(err error, _ int, _ time.Duration) { failed(err) },
	}
}
