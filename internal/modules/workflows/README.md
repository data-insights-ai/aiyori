# workflows

A channel's workflows (docs/adr/0037-workflows.md): one trigger and a
list of steps that act for their owner, within the owner's rights, in
the places the owner reaches. This part of the module keeps the
definitions and their versions and checks them against the catalog of
kinds; the engine that runs them follows.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (`service.go`: `Kinds`, `List`, `Get`, `Validate`, `Create`, `Update`, `Delete`, `Versions`; `personal.go`: a person's data), ports in `ports.go` (`Store`, `Chat`, `Accounts`, `Audit`), types, errors and the realtime event `workflow.changed` |
| `internal/definition/` | the catalog of trigger and step kinds with their fields and results (`kinds.go`), the check of a definition (`definition.go`, `fields.go`) and the catalog as JSON Schema (`schema.go`) |
| `internal/postgres/` | `Store` on the schema `workflows`; migrations, the login's rights (`rights.txt`), sqlc queries, generated `gen/` |
| `internal/httpapi/` | the operations of `api/modules/workflows.yaml` (tag `workflow`) and the module's personal data (`Personal`: `workflows`, `workflowVersions`, `StageActing`) |
| `workflowstest/` | an in-memory fake of `Store` and its `StoreContract` |
| `wire/` | the module's composition root; `wire/wiretest` builds it on `workflowstest` |

- A definition is JSON: `trigger` and `steps`, each with a `kind` and
  the fields `listWorkflowKinds` gives for it. A text field names a
  value of the trigger or an earlier step between double braces; a
  field that names a place, a person or an assistant takes an id, or a
  whole-value reference to one the engine produced, never text.
- The kinds of this release: the triggers `schedule`, `message`,
  `member`, `command`; the steps `assistant`, `post`, `ask`, `wait`,
  `condition`, `entry`, `remind`. `poll` and `document` follow with
  ADR 0038's polls and documents.
- A channel's owners and the workspace's admins manage its workflows;
  its members read them. Whoever writes a version must read every place
  it names, and every assistant it names is an enabled assistant. A key
  limited to channels sees only workflows whose every place is one of
  them.
- Every new definition is a new version; an update names the version it
  read (409 otherwise). At most 50 workflows per channel.
- Who writes a new version or enables a workflow becomes its owner, and
  the version is checked against their rights: a workflow never acts
  with rights its writer lacks. Renaming and disabling keep the owner
  and need no access to its places.
- Erasing the owner pauses the workflow and takes the person's id off it
  and the versions they wrote; who enables it again owns it.
- Every change sends `workflow.changed` with ids only to the channel's
  topic, in the change's transaction.

`Accounts` is answered by the identity service and `Chat` by the chat
service; the module reads no other schema.
