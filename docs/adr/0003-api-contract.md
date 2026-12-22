# 0003 API contract

## Decision

- `api/openapi.yaml` (OpenAPI 3.1) is the contract, bundled by
  `make generate` from `api/core.yaml` and one fragment per feature
  module, `api/modules/<name>.yaml` (ADR 0018). The same command
  generates the Go server interface (`internal/api`, oapi-codegen) and
  the web app's TypeScript schema (openapi-typescript). Generated files
  are committed and never edited; CI fails when they are stale.
- Paths under `/api/v1`, resources plural; `operationId` as `verbNoun`.
- Every operation has one tag, which gives its API key scope (ADR 0009),
  and is usable with an API key and through MCP unless it creates or
  restores access.
- Errors are RFC 9457 problem details with a stable `type` per kind
  (`docs/reference/problems.md`).
- The contract's limits on a request are enforced before any handler and
  answered 400 naming the field and rule, never the value.
- Requests are bounded in size, time and concurrent transfers, so no
  client can hold the api's memory or slots
  (`docs/reference/configuration.md`). Every operation may answer 429.
- Every list answers `items` and `nextCursor`, so a one-page list can
  page later without breaking a client.
- A POST takes an `Idempotency-Key` by the rule in ADR 0033: a retry
  gets the first answer. Only an answer without content, one about a
  posted message, or a created id that the retry reads again is kept;
  nothing deleted or edited since comes back.
- Handler tests check every answer against the contract
  (`internal/api/apitest`).
- Changes are additive; a break ships only in a new minor (0.x) or major
  (ADR 0033).

### Extensions

The contract says what OpenAPI cannot. An operation that leaves one out
takes the safe default.

- `x-permission`: the permission an operation needs (`none`, `admin`,
  `compliance`, ...); the service checks it.
- `x-api-key: false`: only a browser session reaches it.
- `x-channels: true`: a key limited to channels may call it.
- `x-guests: true`: open to guests ([Guests](../explanation/guests.md)).
- `x-scope-group`, `x-admin-rights` (tag): the key dialog's group and
  the levels at which an admin's key acts as admin (ADR 0009).
- `x-also-scopes`: scopes a key needs on top for part of what an
  operation does, which its service checks (approving an agent's
  call, [Trust rules](../explanation/trust-rules.md)); a list of scope names, checked at startup.
- `x-runtime-scopes`: areas of which a key needs the scope at the
  operation's level instead of its tag's, for an operation on an agent
  of either runtime (`assistant` hosted, `identity` external); its
  service checks the one of the agent's runtime (ADR 0040).
- `x-any-scopes`: scopes that each let a key call the operation in
  place of its tag's: a collection over several modules' data
  (`/proposals`), whose service lets each scope reach its own module's
  part. A key that held an older operation's scope keeps working on
  its replacement, with no step of its own.
- `x-body-limit`, `x-stream`: a larger body, a longer transfer.
- `x-idempotent`: the answer field naming the posted message,
  `get <operationId>` for the read of what a create made, or `false`
  for a POST whose content-free answer is still not to be kept (ADR
  0033).
- `x-latency-excluded`: answers at a model's pace, outside the latency
  objective.
- `x-endpoints`, `x-access` (fragment): a module's routes outside the
  contract (MCP, A2A, SCIM, signed webhooks, internal) and who reaches
  them; the api does not start on a route that does not match.
- `x-audit-actions`, `x-personal-data` (fragment): a module's audit
  actions and its fields of a person's export (ADR 0016).

## Alternatives

- **Code first** (rho-kit's `httpx/openapigen`): the web app and mocks
  would need a running backend, and the contract would change as a side
  effect of code.
- **gRPC or Connect**: browsers, AI agents and MCP speak HTTP and JSON.
