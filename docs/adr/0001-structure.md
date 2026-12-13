# 0001 Structure

## Decision

- Code is split by domain: six cores (`internal/identity`,
  `internal/chat`, `internal/notify`, `internal/audit`,
  `internal/compliance`, `internal/realtime`) and feature modules
  (ADR 0018).
- A domain's root package holds its types, service and ports; adapters
  are sub-packages, `httpapi/` and `postgres/` (with migrations).
- A port is defined where it is used, as narrow as that use. Only the
  module slots in `internal/module` are defined centrally.
- `internal/app` is the only composition root and the only importer of
  core adapters and modules' `wire` packages. No `platform` or `common`
  package: infrastructure comes from rho-kit.
- Cores depend one way: `audit` ← `identity` ← `notify` ← `chat`, all
  ← `compliance` and `realtime`. No core imports realtime or a module.
  A part calls another's service, never its tables, and plugs in
  through a port the other defines (`notify.Conversations`).
- Shared test fakes go into a `<name>test` package once a second
  package needs them.
- `depguard` (`.golangci.yml`) and `internal/checks` enforce this.

## Alternatives

- **Layered packages** (`handlers/`, `services/`): every change touches
  every layer, and nothing guards another area's tables.
- **A `platform` package**: duplicates rho-kit and hides its gaps.
- **Microservices**: one team, one server, one database.
