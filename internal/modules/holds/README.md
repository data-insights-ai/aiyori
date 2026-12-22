# holds

Legal hold and eDiscovery export (docs/explanation/legal-holds.md): a hold keeps what a matter
covers, whatever retention, an erasure or a deletion would remove, and
its export hands it over as one verifiable file. A feature module (ADR
0018) behind two core ports: chat asks `chat.Holds` inside every removal
for good, compliance asks `compliance.Hold` what an erasure must keep.
This module implements both (`Ports.Holds`); neither core imports it.

| Path | Holds |
|---|---|
| `*.go` | `Service`: `Create`, `Update`, `Release`, `Hold`, `Holds`, `SearchChannels`, `Settings`, `SetSettings`, `Steps`, `Held` (chat's port), `CustodianIn` (compliance's), `ForbidsEncryptedChannels`, `Custodies` and `ErasePerson`; `Caller`, `CheckReason`, `Target`, which the export part shares; the ports `Store`, `Chats`, `Accounts`, `Audit` |
| `internal/export/` | the export part: `Service` (`Request`, `Exports`, `Export`, `Run`, a step of the job's work (`run.go`), `Resume`, `Download`, `Key`, `Expire`), what a step saves for the next (`progress.go`) and the zip over several steps (`archive.go`), what the zip holds (JSON Lines, files, `rsmf.go`'s RSMF 2.0 rendering), the signed manifest (`Signer`, `Verify`) and `Sources`, its reader of chat, identity, the kept membership history and what modules keep of conversations (`module.Held`) |
| `internal/postgres/` | the schema `holds` (`holds`, `custodians`, `channels`, `settings`, `exports`, `member_changes`), `Store`, `Exports` and `Members`, and the api's and work role's rights |
| `internal/members/` | the membership history holds keep: `Service` (`Keep`, which the sweep runs, and `History`, which the export reads), copied from the audit log into `holds.member_changes` before its retention prunes it (docs/explanation/legal-holds.md) |
| `internal/jobs/` | the River queue `holds`, which writes one export's step at a time in the api |
| `internal/httpapi/` | the operations (fragment `api/modules/holds.yaml`, tag `holds`); `Personal`: the export's `legalHolds`, the erasure, the retention of exports and of the kept membership history |
| `holdstest/` | in-memory stores and a harness on the real chat core |
| `wire/` | `Module()`: the build with `Ports.Holds` in the api and, read only, in the work role, the job, and `Offers` |

- What a hold covers is decided in one place: `chat.Hold.Covers` and the
  SQL function `chat.held`.
- Only a compliance account (`identity.RoleCompliance`) acts, never a key
  limited to channels; every step needs a reason, kept as the hold's
  step (`holds.steps`, `Steps`) in the change's transaction, and is
  audited with the step's id only, since admins read the audit log.
- A change of the holds takes chat's holds lock exclusively
  (`chat.HoldsLock`); a removal takes it shared, so neither misses the
  other.
- The export is signed with a key derived from `INTEGRATION_KEY` and is
  downloaded once. Encrypted channels are exported as ciphertext
  (ADR 0006).
