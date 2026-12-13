# imports

Imports from Mattermost: an admin uploads a bulk export, or the operator
hands a larger one over on the host (`aiyori import-archive`); the admin
picks its team, its people's accounts and bots, and the import writes
people, channels, conversations and messages through identity and chat.
A feature module (ADR 0018) above identity and chat; it owns the schema
`imports`. What it does with each field:
`docs/reference/mattermost-import.md`, which `reference_test.go` keeps in
step with the decoder.

| Path | Holds |
|---|---|
| `*.go` | `Run` and its types; `Service` |
| `internal/steps/` | an import's run a step at a time, and what each line becomes |
| `internal/people/` | the People step: suggesting and matching each person's account |
| `internal/mattermost/` | the bulk export's format and the archive's checks |
| `internal/httpapi/` | the operations of `api/modules/imports.yaml`, admins only; `Personal` |
| `internal/hostarchive/` | the role `import-archive` |
| `internal/postgres/` | the schema `imports`: `runs`, `problems`, `objects`, `given`; `rights.txt`, `rights-work.txt` |
| `internal/jobs/` | the step worker and the daily walk `imports.forget_gone` |
| `importstest/` | the in-memory store |
| `wire/` | `Module()`, the work role's walk, the role `import-archive` |

## Ports

- Accounts go through identity (`ImportTargets`), channels and messages
  through chat. The module hears `message.deleted`.
- The work role's login reads and deletes `given` and nothing else.

## Rules

- The archive is untrusted: stored encrypted, checked as a zip before a
  line is read; attachment types come from their bytes.
- Each step saves where it stopped and queues the next in the same
  transaction, one River job per import, so a crash goes on from the
  last saved line.
- Each object gets a deterministic id from a natural key; `objects`
  records what became what. A second run makes only what is new and
  never brings back what was deleted here.
- A line that fails or names something not imported is skipped and
  recorded as a problem, never half written.
- Only the address of an enabled member preselects an account; a choice
  is checked again when the run starts.
- The end of a run is audited with counts, never content.
