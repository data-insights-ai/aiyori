// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package wire is the demo module's composition root
// (docs/adr/0018-feature-modules.md): it reads the module's settings,
// answers the visit operation, runs the sweep of ended visits in demo mode
// and adds the reset role. Only the module list in internal/app imports it.
package wire

import (
	"context"
	"errors"
	"uuid"

	"github.com/bds421/rho-kit/core/v2/config"

	"github.com/data-insights-ai/aiyori/internal/api"
	"github.com/data-insights-ai/aiyori/internal/identity"
	"github.com/data-insights-ai/aiyori/internal/module"
	"github.com/data-insights-ai/aiyori/internal/modules/demo"
	"github.com/data-insights-ai/aiyori/internal/modules/demo/internal/httpapi"
	"github.com/data-insights-ai/aiyori/internal/modules/demo/internal/reset"
)

// Name is the module's name: its fragment and settings' prefix.
const Name = "demo"

// none is why the module declares no personal data of its own: a visitor
// is an account of identity's, and compliance erases it, with every
// module's traces, once its visit ended (compliance.EraseVisitor).
const none = "the demo keeps no table; a visitor is an identity account, which compliance erases with every part's traces"

// Module is the demo: its visits, their sweep and the reset role.
func Module() module.Module {
	return module.Module{
		Name: Name,
		Configure: func(env *module.Env) module.Build {
			s := Settings(env)
			return func(core module.Core) (module.Provides, error) { return build(core, s) }
		},
		Commands: []module.Command{{
			Name:  Name,
			Usage: "reset a demo instance (DEMO_MODE=true) to its seed, as the schema owner: demo [-every 24h]",
			Run: func(ctx context.Context, env *module.Env, core module.CommandCore, args []string) error {
				s := Settings(env)
				if err := env.Err(); err != nil {
					return err
				}
				role, err := reset.New(core, s)
				if err != nil {
					return err
				}
				return role.Run(ctx, args)
			},
		}},
	}
}

// Settings reads the module's settings (docs/reference/configuration.md,
// Demo mode).
func Settings(env *module.Env) demo.Settings {
	s := demo.DefaultSettings
	s.SweepEvery = env.Duration("DEMO_SWEEP_INTERVAL", s.SweepEvery)
	s.APIAddr = config.Get("DEMO_API_ADDR", "")
	s.APICAFile = config.Get("DEMO_API_CA_FILE", "")
	return s
}

// build answers the visits through identity and, in demo mode, sweeps the
// ended ones, woken by identity's session.ended; off, a visit is 404 and
// nothing is swept. In demo mode it refuses a core without compliance's
// erasure or identity's sign-ins, which the sweep and the visit need.
func build(core module.Core, s demo.Settings) (module.Provides, error) {
	p := module.Provides{
		API:      api.DemoPart{DemoOperations: httpapi.NewHandlers(core.Accounts(), core.SignIns)},
		Personal: module.Personal{None: none},
	}
	if core.Identity == nil || !core.Identity.Demo() {
		return p, nil
	}
	if core.EraseVisitor == nil || core.SignIns == nil {
		return p, errors.New("demo mode needs Core.EraseVisitor and Core.SignIns")
	}
	sweep := demo.NewSweep(core.IdentityParts.Visitors, eraser(core.EraseVisitor), s.SweepEvery, core.Logger)
	core.Background("demo-visits", module.Cleanup(sweep.Run))
	// Waking is quick and idempotent, as a job that runs twice requires.
	p.Hears = map[module.CoreEvent]module.Hear{
		module.CoreEvent(identity.SessionEnded): func(context.Context, []byte) error { sweep.Wake(); return nil },
	}
	return p, nil
}

// eraser is compliance's erasure as the sweep's port.
type eraser func(ctx context.Context, person uuid.UUID) error

// EraseVisitor implements demo.VisitEraser.
func (e eraser) EraseVisitor(ctx context.Context, person uuid.UUID) error { return e(ctx, person) }
