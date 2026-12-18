// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package settings reads the configuration the roles share from the
// environment: key-encryption keys, demo mode, retention and other sweeps,
// the blob store and telemetry. Each Load collects its errors, so a role
// that starts misconfigured names every wrong variable at once.
package settings

import (
	"context"
	"slices"
	"time"

	"github.com/bds421/rho-kit/core/v2/config"
	"github.com/bds421/rho-kit/core/v2/redact"
	goredis "github.com/redis/go-redis/v9"

	"github.com/data-insights-ai/aiyori/internal/app/auditing"
	"github.com/data-insights-ai/aiyori/internal/app/cores"
	"github.com/data-insights-ai/aiyori/internal/identity"
)

// The defaults of demo mode (docs/reference/configuration.md, Demo mode).
const (
	// DefaultDemoMaxVisitors is how many visitor accounts exist at once.
	DefaultDemoMaxVisitors = 50
	// DefaultDemoVisitsPerAddress is how many visits one client address
	// starts per hour.
	DefaultDemoVisitsPerAddress = 5
	// DefaultDemoVisitLength is a visit's session lifetime and idle timeout.
	DefaultDemoVisitLength = time.Hour
)

// DemoVisitLimiter is the rate limiter of the visits per client address.
const DemoVisitLimiter = "demo-visits-per-address"

// demoLanguages are the languages of the demo's seed and scripted answers.
var demoLanguages = []string{"en", "de", "es"}

// Demo is demo mode (docs/reference/configuration.md, Demo mode):
// off unless DEMO_MODE=true, and then nothing else changes but what it
// names.
type Demo struct {
	// On: the sign-in page offers one-time visits, the api keeps no audit
	// log, refuses what sends data out and starts only on a demo database;
	// off, it refuses one.
	On bool
	// language is DEMO_LANGUAGE, for the seed, the visitors' names and the
	// scripted model.
	language string
	// MaxVisitors, VisitsPerAddress (per hour) and visitLength bound the
	// visitor accounts.
	MaxVisitors, VisitsPerAddress int
	visitLength                   time.Duration
}

// LoadDemoConfig reads DEMO_MODE and, for it, DEMO_LANGUAGE,
// DEMO_AI_LIMIT, DEMO_MAX_VISITORS, DEMO_VISITS_PER_ADDRESS and
// DEMO_VISIT_LENGTH; the demo module reads its own settings.
func LoadDemoConfig(errs *[]error) Demo {
	c := Demo{
		language:         config.Get("DEMO_LANGUAGE", "en"),
		MaxVisitors:      Count("DEMO_MAX_VISITORS", DefaultDemoMaxVisitors, errs),
		VisitsPerAddress: Count("DEMO_VISITS_PER_ADDRESS", DefaultDemoVisitsPerAddress, errs),
		visitLength:      Duration("DEMO_VISIT_LENGTH", DefaultDemoVisitLength, errs),
	}
	switch raw := config.Get("DEMO_MODE", "false"); raw {
	case "true":
		c.On = true
	case "false":
	default:
		*errs = append(*errs, redact.Safef("DEMO_MODE must be true or false, got %q", raw))
	}
	if !slices.Contains(demoLanguages, c.language) {
		*errs = append(*errs, redact.Safef("DEMO_LANGUAGE must be one of %v, got %q", demoLanguages, c.language))
	}
	return c
}

// checkStorage requires disk storage while On: the reset empties the
// directory, and a bucket would keep the visitors' files.
func (c Demo) checkStorage(s Storage, errs *[]error) {
	if c.On && s.kind != "disk" {
		*errs = append(*errs, redact.Safe("DEMO_MODE=true needs STORAGE=disk: the demo reset empties STORAGE_DIR"))
	}
}

// SessionLength is the identity sessions' lifetime and idle timeout:
// a visit's while on, the defaults (zero) otherwise.
func (c Demo) SessionLength() time.Duration {
	if !c.On {
		return 0
	}
	return c.visitLength
}

// Identities builds the api's identity module, in demo mode while on, and
// checks the database against the mode (identity.CheckDemo): a demo
// database outside demo mode, or a workspace's in it, stops the api at
// start. perAddress limits the visits per client address.
func (c Demo) Identities(build cores.NewIdentity,
	store identity.Store, redis goredis.Cmdable, perAddress identity.Limiter, opts ...identity.Option,
) (*identity.Service, error) {
	if d := c.Settings(perAddress); d != nil {
		opts = append(opts, identity.WithDemo(*d))
	}
	service := build(store, redis, opts...)
	return service, service.CheckDemo(context.Background())
}

// LoadDemo reads demo mode; it checks storage against it and keeps audit
// from recording while on.
func LoadDemo(storage Storage, audit *auditing.Config, errs *[]error) Demo {
	demo := LoadDemoConfig(errs)
	demo.checkStorage(storage, errs)
	audit.Discard = demo.On
	return demo
}

// Settings are identity's demo mode with perAddress bounding the visits
// of one client address; nil while off.
func (c Demo) Settings(perAddress identity.Limiter) *identity.DemoSettings {
	if !c.On {
		return nil
	}
	return &identity.DemoSettings{Language: c.language, MaxVisitors: c.MaxVisitors, PerAddress: perAddress}
}
