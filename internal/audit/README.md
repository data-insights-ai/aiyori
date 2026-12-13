# audit

The audit log (`docs/adr/0011-audit-log.md`): who did what to what, when,
from which address and in which request, append-only and HMAC-chained in
rho-kit's audit log.

| Path | Holds |
|---|---|
| `*.go` | `Entry`, the actions, `Service` (`Record`, `List`, `Export`, `Accept`), `NewRecorder` and `Handed` for the work role, the port `Runs` (who asked a run, set by the assistant module), `WithRequest` |
| `httpapi/` | the operations tagged `audit`: listing and the CSV or JSON export |
| `audittest/` | `Recorder`, an in-memory recorder for the modules' tests |

- It knows no other module. A module with something to record defines a
  port `Audit` with `Record(ctx, audit.Entry)`, which `Service` satisfies
  (wired in `internal/app`), and adds its actions here and to the
  contract's `AuditAction`.
- An entry names identifiers, fields, roles and scopes, never content or
  secrets. `Record` runs after the change committed and never fails its
  caller.
- The work role holds no chain key: its `Service` is a recorder that
  hands each entry to the api (`internal/app/auditing`, `Handover`),
  which checks and chains it (`Accept`).
- Only admins read (`requireAuditor` in `internal/app`). The store and
  its migrations are rho-kit's; the grants are in
  `internal/app/migrations/audit`, the retention in
  `internal/app/auditing/auditretention.go` (ADR 0016).
