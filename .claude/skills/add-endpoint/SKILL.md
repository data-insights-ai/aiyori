---
name: add-endpoint
description: Add or change an Aiyori API operation, from the OpenAPI contract through the Go handler, the service, the web mock and the tests. Use for any change to api/core.yaml, a module's fragment api/modules/*.yaml or an HTTP handler.
---

# Add or change an API operation

The contract comes first; everything else is generated from it or checked
against it (`docs/adr/0003-api-contract.md`).

1. **Contract.** Edit the module's fragment `api/modules/<name>.yaml`, or
   `api/core.yaml` for the core (ADR 0018); `make generate` bundles them
   into `api/openapi.yaml`. Follow the conventions of ADR 0003: resource
   paths in plural, `operationId` as `verbNoun`, problem details for
   errors, cursor pagination for lists. Give it exactly one tag, which
   names its API key scope (ADR 0009), and state the extensions that
   apply from the table in `docs/adr/0003-api-contract.md` (Extensions):
   `x-permission` always; a new tag its `x-scope-group` and its scopes
   as constants in `internal/identity/scopes.go`, which code names
   (`identity.ScopeX`, never a string or a constant of its own;
   `TestTheScopeConstantsAreTheContracts` holds the list to the
   contract); `x-channels` and `x-guests` when a limited key or a guest
   may call it; `x-api-key: false` only when a key must not
   reach it; a large body or a long transfer; a new audit action; a
   field of the personal data export, which the module's personal-data
   part writes (`moduletest.Export` checks it). When the operation lets
   admins do more without `x-permission: admin` (`ActsAsAdmin`,
   `Access.Admin`), its tag's `x-admin-rights` names that level;
   `TestAKeysAdminRightsAreItsAreas` (identity/httpapi) and the per-area
   tests in `internal/app` show it. Work that runs later on a key's
   behalf calls `Principal.ForOperation` with the scope of what it does
   (ADR 0009). Change additively: a new optional field or operation.
   Removing or renaming a field or operation, making a request field
   required or removing a value from a request enum breaks clients of the
   last release (ADR 0033): keep the old form beside the new one, or mark
   the commit `!` with `BREAKING CHANGE:` so it ships in the next minor
   (0.x) or major. `make api-breaking` shows what oasdiff calls breaking.
2. **Generate.** `make generate`. This rewrites the Go server interface and
   the TypeScript schema.
3. **Service.** Put the behaviour in the service of the part whose domain
   it is, not in the handler: a module's root or its sub-package
   (`internal/modules/<name>/internal/<part>/`), or a core's part
   (`internal/<core>/<part>/`, built on the core's `Kernel`). A core's or
   module's root holds only the kernel or facade, shared types, ports,
   errors and events; an operation that composes a transaction across
   parts is a part of its own (`chat/messages`, `identity/accounts`).
   A new domain is a new part, never a file in the root. The permission check happens in the service, with the
   caller from the context. Test it with the module's in-memory fakes.
4. **Handler.** Implement the fragment's generated interface
   (`api.<Name>Operations`) in `internal/modules/<name>/internal/httpapi/`,
   which `wire/module.go` returns as the module's `API` part (the core's in
   `internal/<package>/httpapi/`). A handler only translates: request to service
   call, result or error to response. Its tests serve it through
   `apitest.Validated`, or check a strict handler's answer with
   `apitest.Answer` (`internal/api/apitest`), which fail a test on any
   answer the contract does not allow, and answer errors with
   `apitest.Error`, as the api does. A module's errors get their HTTP
   status through `Provides.Status` and `Provides.Detail`, not a case in
   `internal/app`.
5. **Realtime.** If other people's screens must change, follow the
   `add-realtime-event` skill.
6. **MCP and assistants.** Nothing to do for MCP: its `describe_api` and
   `call_api` reach every operation an API key may call, within the key's
   scopes and channels and a guest's rights. The built-in assistants reach
   a module's functions only through a `module.AssistantTool`
   (`add-assistant-tool`): decide whether an assistant should do this.
7. **Mock.** Add or change the handler in the owning feature's
   `web/src/features/<feature>/mocks/` (its `index.ts` lists the handlers,
   its manifest loads them) so the web app works without the backend.
8. **Docs.** Update the module's `README.md` if what it owns changed.

## Done when

```sh
make check-generated lint test
```

It passes, and the diff contains the contract, the generated files, the
service with its tests, the handler, and the mock.
