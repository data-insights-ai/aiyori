---
name: add-module
description: Add an Aiyori feature module or a part of one, or a part of a core (chat, identity, notify), from its schema and API fragment through the wire, the module list and the web feature with its manifest. Use for every new feature and every new domain inside one.
---

# Add a module or a part

Read `docs/adr/0018-feature-modules.md` first ("Two levels", "The slots",
"Worked example: artifacts"). A feature is a module; a further domain
inside a module or a core is a part. Search for what exists before you add
anything (`docs/reference/folder-structure.md`); a second implementation
of the same thing is a finding.

## Which one

- **A new feature** with its own data or switch: a module,
  `internal/modules/<name>`, with one schema and one line in the module
  list.
- **A new domain inside a module**: a part,
  `internal/modules/<name>/internal/<part>/`, one domain whatever its
  size. Its own adapters may sit under it; shared adapters stay beside
  the parts.
- **A new domain inside a core**: a part, `internal/<core>/<part>/`,
  built as `New(core, store, opts...)` on the core's `Kernel`. Add it to
  `core-parts-know-their-root` in `.golangci.yml`. Callers use the part,
  never a forwarding method on the root.
- **An operation that composes one transaction across parts** is a part
  of its own. Each step it calls is a function of the part whose domain
  it is, which takes the transaction and its events and opens none.

## A new module

1. **Contract.** `api/modules/<name>.yaml` with one tag and its
   `x-scope-group`, the scopes it gives (constants in
   `internal/identity/scopes.go`), `x-permission`, `x-audit-actions`,
   `x-personal-data`, and routes outside the contract under `x-endpoints` with `x-access` (ADR 0003,
   Extensions; `add-endpoint`).
2. **Schema.** Migrations, queries and `rights*.txt` in
   `internal/modules/<name>/internal/postgres/` (`add-migration`).
3. **Root.** `internal/modules/<name>/`: the service facade, its ports,
   errors and events; the fakes in `<name>test`, with the store's
   `StoreContract` that the fake's unit test and the PostgreSQL store's
   integration test both run.
4. **Wire.** `wire/module.go`: settings through `Env`, the build on
   `module.Core`, its rate limits in `Module.Limits` (asked for by name
   with `Core.LimiterOf`), and `Provides` with its API part, statuses,
   queues, slots and personal data (`module.Personal`: `None`, or `Export` and
   `Erase`). Calls to other modules go through `Needs` and `Offers`, each
   taken with `module.Need`; what a module that needs this one gives it
   is a `Provides` slot (and `Work` slot for the work role) that
   `internal/app/moduleslots.go` binds late on `Core` (`RunCosts`,
   `Agents`, `Webhooks`, `Skills`, `Builtins`), never a setter. Add its line to
   `internal/app/features`, its stage to `erasureOrder`, and a
   `wire/wiretest` with its `featurestest` line when its build needs the
   schema.
   A background loop runs on `Core.Background` with its rounds through
   `module.Every`, `module.Round` or `module.Gated`, so they wait while
   the module is switched off; one that deletes data at its time to live
   is `module.Cleanup` (a periodic task: `Work.Cleanups`), and runs anyway;
   any other says why with `//always-on: <why>` (`internal/checks`).
5. **Personal data.** `moduletest.Export` holds the export to the
   fragment's fields; test erase, then export again.
6. **Web.** `web/src/features/<name>/` with `manifest.ts` (routes,
   settings, admin, channel tabs, message parts, composer actions,
   sidebar, notices, realtime, mocks), its `mocks/` and `realtime.ts`, its
   texts in `src/i18n/locales/{en,de,es}.json`, and its line in
   `web/src/app/features.ts`. Its name is the module's:
   `src/app/features.test.ts` compares both lists.
7. **AI first.** Every function in the API (`add-endpoint`, step 6);
   decide for each whether an assistant should do it
   (`add-assistant-tool`).
8. **Docs.** The module's `README.md`, `folder-structure.md`, and the
   handbook page (`docs/how-to/use/` or `administer/`, in English only)
   when people or admins see it.

## Done when

```sh
make generate lint test
go vet -tags integration ./...
```

All pass.
