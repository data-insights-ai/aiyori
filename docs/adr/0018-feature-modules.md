# 0018 Feature modules

## Context

Wired centrally, a feature edits dozens of central files, a test stack
that misses a new field crashes on a nil pointer, and a reviewer cannot
see the feature as one piece. Ports and adapters and the core's
dependency direction are in ADR 0001.

## Decision

- **A module** is a feature compiled into the binary: its folders, its
  contract fragment `api/modules/<name>.yaml` and one line in the module
  list (`internal/app/features/features.go`). Code earns a module when
  it owns a schema, can be switched off, or could be owned by someone
  else. The core (identity, chat, realtime, audit, notify, compliance)
  is never switched off.
- A module has one schema and one public root package; others import
  only that root and its fakes, and never touch its schema, also not in
  one transaction: a service joins its caller's transaction through the
  context.
- **Slots** (`internal/module`) are only for fan-out, where the core asks
  every module the same question: schema, configuration, limits,
  events, personal data, assistant tools. A module returns an explicit
  struct the compiler checks; `module.BuildAll` refuses an incomplete
  one. Calls between modules stay ports and outbox events.
- Tests and linters hold the rules (depguard, `internal/checks`).

How it works: [Feature modules](../explanation/modules.md); the steps
are the `add-module` skill.

## Consequences

- A feature is one directory, one fragment and one line per list;
  compliance and the app do not grow per module.
- The contract, `sqlc.yaml` and parts of the Caddyfile and alert rules
  are generated.

## Alternatives

- **Central wiring**: every feature's cost, and nil pointers.
- **Runtime plugins**: one team ships one binary; outsiders extend
  through webhooks, MCP and A2A.
- **Hooks into every pipeline**: the core's order becomes the modules'
  business.
