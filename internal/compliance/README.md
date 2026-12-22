# compliance

Retention, a person's data export and account deletion
(`docs/adr/0016-retention-and-personal-data.md`). It sits above every
other module and asks each through its ports.

| Path | Holds |
|---|---|
| `*.go` | `Policy`, `ChannelRetention`, `Service` (`Policy`, `SetPolicy`, `ChannelRetention`, `SetChannelRetention`, `Sweep`, `Export`, `DeleteMyAccount`, `DeleteAccount`, `EraseVisitor`), the ports, `Hold` |
| `httpapi/` | the operations tagged `compliance`; the export streamed as JSON |
| `postgres/` | the schema `compliance`: the workspace's policy, the channels' own periods, the deletions not yet finished |
| `compliancetest/` | in-memory store and modules, for the service's and the adapter's tests |

- No module knows it (depguard `modules-know-no-compliance`). It calls
  the cores through ports and every module's personal data through the
  personal-data slot (`Deps.Parts`, `module.Personal`, ADR 0018). Those
  methods check no caller, so compliance checks first.
- A deletion is recorded before it starts and runs in stages: identity
  ends the account, then the parts that act in the person's name
  (`StageActing`), then chat and notify, then the other parts
  (`StageData`). Every step may run again, so `Sweep` finishes one that
  stopped after the account ended; one that ended nothing (refused, or
  failed before) it drops and logs, never carries out, unless it was
  asked for anew. `user.deleted` is recorded once, in the transaction
  that marks the deletion as audited: by the request, or by the sweep
  (`by: sweep`) when the request could not, naming who asked. Legal holds keep what they cover (docs/explanation/legal-holds.md).
- A changed policy commits with its realtime event through the outbox.
- The audit log's retention is not here:
  `internal/app/auditing/auditretention.go`.
