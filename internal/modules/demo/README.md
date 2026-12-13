# demo

The demo of a demo instance (`DEMO_MODE`, `deploy/OPERATIONS.md`, Demo
mode): one-time visits, the sweep that erases a visit once it ended, and
the role `aiyori demo` that resets the instance and seeds it through the
public API. A feature module (ADR 0018) without a schema.

| Path | Holds |
|---|---|
| `*.go` | `Settings`; `Sweep`, which erases the ended visits through compliance (`Core.EraseVisitor`), on its timer and soon after identity's `session.ended` (`Provides.Hears`) |
| `internal/httpapi/` | `startDemoVisit`, tagged `identity`, public (fragment `api/modules/demo.yaml`); identity's visitor accounts answer it, signed in with identity's cookie (`Core.SignIns`) |
| `internal/reset/` | the role (`module.Command`): the core empties the demo and mints the personas' keys (`module.CommandCore`), the seed runs through the public API, tried again while the api is not ready, and the keys go |
| `internal/seed/` | the seed: an outside client of the public API (depguard keeps it to the contract), its texts in `seed/{en,de,es}.json` |
| `wire/` | `Module()`: the settings `DEMO_SWEEP_INTERVAL`, `DEMO_API_ADDR` and `DEMO_API_CA_FILE`, the build and the role |

- Demo mode is the installation's mode, not the module's: it shapes the
  core before any module builds, so `internal/app` reads the `DEMO_*`
  settings of the core, and the database reset is the core's
  (`internal/app/demoreset.go`).
- Without demo mode the module starts nothing: identity answers a visit
  404 and the role refuses to run.
- A visitor is an identity account; compliance's `EraseVisitor` erases
  it.
