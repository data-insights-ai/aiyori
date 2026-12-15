# workflows

A channel's workflows (docs/adr/0037-workflows.md): one trigger and a
list of steps that act for their owner, within the owner's rights, in
the places the owner reaches. The module keeps the definitions and their
versions, checks them against the catalog of kinds, and runs them.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (`service.go`: `Kinds`, `List`, `Get`, `Validate`, `Create`, `Update`, `Delete`, `Versions`, and `Access` and `Pause` for the runs; `personal.go`: a person's data), the runs' types and limits (`runs.go`), ports in `ports.go` (`Store` with its `RunStore`, `Chat`, `Accounts`, `Audit`), types, errors and the realtime events `workflow.changed` and `workflow_run.changed` |
| `internal/definition/` | the catalog of trigger and step kinds with their fields and results (`kinds.go`), the check of a definition (`definition.go`, `fields.go`) and the catalog as JSON Schema (`schema.go`) |
| `internal/engine/` | a checked definition as a run reads it: paths of steps and which comes next (`program.go`), values between steps and conditions (`values.go`), a schedule's next time and a wait's end (`timing.go`); no state, no calls |
| `internal/runs/` | `Service` on the root: starting runs (`runs.go`: `Start`, and `List`, `Get`, `Cancel`, `Retry`), the triggers (`triggers.go`: `MessagePosted`, `MemberAdded`, `Round` for waits and schedules), the job's step (`advance.go`: `Advance`) and the steps (`steps.go`), with its ports `Definitions`, `Chat`, `Accounts`, `Audit` |
| `internal/jobs/` | the River queue `workflows` and its job `workflows.advance` in the api |
| `internal/postgres/` | `Store` on the schema `workflows`; migrations, the login's rights (`rights.txt`), sqlc queries, generated `gen/` |
| `internal/httpapi/` | the operations of `api/modules/workflows.yaml` (tag `workflow`) and the module's personal data (`Personal`: `workflows`, `workflowVersions`, `workflowRuns`, `StageActing`) |
| `workflowstest/` | an in-memory fake of `Store`, its `StoreContract` and `RunStoreContract`, and `Queue`, which records the jobs a postgres store enqueues |
| `wire/` | the module's composition root: the round every 30 seconds in each api replica, the queue, the events heard; `wire/wiretest` builds it on `workflowstest` |

- A definition is JSON: `trigger` and `steps`, each with a `kind` and
  the fields `listWorkflowKinds` gives for it. A text field names a
  value of the trigger or an earlier step between double braces; a
  field that names a place, a person or an assistant takes an id, or a
  whole-value reference to one the engine produced, never text.
  `validateWorkflow` also takes `{"example": "<label>"}` there, checked
  for its form only; storing refuses it.
- The kinds of this release: the triggers `schedule`, `message`,
  `member`, `command`; the steps `assistant`, `post`, `ask`, `wait`,
  `condition`, `entry`, `remind`. The engine runs `post`, `wait` and
  `condition` so far; a step of another kind fails its run as
  `stepUnavailable`. `poll` and `document` follow with ADR 0038's polls
  and documents.
- A channel's owners and the workspace's admins manage its workflows
  and their runs; its members read them, a run's data only the managers.
  Whoever writes a version must read every place it names, and every
  assistant it names is an enabled assistant. A key limited to channels
  sees and starts only workflows whose every place is one of them.
- Every new definition is a new version; an update names the version it
  read (409 otherwise). At most 50 workflows per channel.
- Who writes a new version or enables a workflow becomes its owner, and
  the version is checked against their rights: a workflow never acts
  with rights its writer lacks. Renaming and disabling keep the owner
  and need no access to its places.
- Erasing the owner pauses the workflow and takes the person's id off it,
  the versions they wrote and the runs they started; who enables it
  again owns it.
- Every change sends `workflow.changed`, every run's change
  `workflow_run.changed`, with ids only to the channel's topic, in the
  change's transaction.

## Runs

- A run is a row on the version it started with and a row per step it
  reached. A trigger starts one run per workflow and event: the message,
  the member, the schedule's time, the request (`trigger_key`). Under the
  workflow's lock a run is skipped past 120 runs in an hour, queued past
  10 open ones (and started when one ends), and running otherwise.
- The job `workflows.advance` does one step and is enqueued in the
  transaction that leaves the run running. It rebuilds the owner as
  they authenticate now, without the key that enabled the workflow, and
  checks they read the run's channel; then it claims the step, which
  fixes its effect id, acts, and moves the run only from the state it
  read. A job that runs twice posts once: chat is idempotent on the id.
- A step the owner may no longer do (a place they left, a disabled
  account) fails the run and pauses the workflow; any other failure
  follows the step's `onFailure`. Five failed runs in a row pause it.
  A run still open after 30 days fails as `timedOut`.
- A wait stores its end; the round (`Round`) wakes the runs whose wait
  ended and fires the schedules that are due, claiming rows with `SKIP
  LOCKED`. A schedule's missed times fire once; a time that passed while
  the workflow was disabled fires nothing.
- `post` posts as the workflow's own service account ("Workflow:
  <name>", made at its first post), after chat said the owner may post
  there; the owner adds the account to a place the first time it posts
  there, as an incoming webhook's account is added; deleting the
  workflow disables the account. A person in a text becomes a mention;
  a text value has its mentions escaped.
- A `message` trigger reads the message as the owner and fires only on a
  person's message, so a workflow's own posts, assistants and
  integrations start nothing. A direct or end-to-end encrypted
  conversation is never a place.

`Accounts` is answered by identity and `Chat` by the chat service and
its messages and channels parts; the module reads no other schema.
