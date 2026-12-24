# datasets

The data sets of a channel: small tables that a workflow or a program
fills and that a page shows live ([Live data](../../../docs/explanation/data-sets.md)).

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (`service.go`) with creating, reading and deleting; who sees a data set and what changing that does to its rows (`readers.go`); writing and reading rows (`rows.go`, `columns.go`); the workflows that fill it and their first write, which may wait for a person (`fillers.go`, `fill.go`, `waiting.go`, `proposals.go`); the setting `own`, which calls each reader's connection (`source.go`); the policy (`policy.go`), a person's data and retention (`personal.go`), legal holds (`held.go`), ports in `ports.go`, the live block `data` (`live.go`), errors and events |
| `internal/postgres/` | `Store` on the schema `datasets`; migrations, the api login's rights (`rights.txt`), sqlc queries, generated `gen/` |
| `internal/httpapi/` | the operations of `api/modules/datasets.yaml`, the proposals of the kind `dataSetWrite`, the personal data (`dataSets`, `dataSetRows`, `StageData`) and the part of a legal hold's export (`data-sets.jsonl`) |
| `internal/assistanttool/` | the assistants' `read_data_set` (`tool.go`) and `create_data_set` (`create.go`), which creates one for a dashboard as the assistant |
| `datasetstest/` | an in-memory fake of `Store`, the contract every store holds (`StoreContract`) and `Harness`, the service on the real chat service |
| `wire/` | the module's composition root, with the operator's ceilings (`DATASETS_MAX_*`); `wire/wiretest` builds it on `datasetstest` |

- One rule says who reads rows and name: `Service.chosen` for a caller,
  `Service.AllRead` for everyone who reads an assistant's answer. Who
  reads the channel and is not chosen gets the state `restricted`.
- A row keeps whose rights wrote it. Widening keeps only the rows of who
  widens and detaches the other workflows: they write nothing until
  their owner agrees to the readers (`Reattach`). A run's data is shown
  only if its owner had agreed when it began (`Filler.AttachedAt`).
- A workflow's step writes once: the first row's id is the step's effect
  id. Its first write that waits holds all its rows: accepted, it goes
  through only with those (`digestOf`). A run that ends takes it back
  (`Withdraw`), and nobody accepts it once no step waits
  (`Workflows.Waits`).
- Rows are in the order of writing by their id (UUIDv7); a row that
  replaces another of the same key gets a new one.
- What a legal hold covers, a write that waits too (`takeBack`), is
  copied to `kept_rows` before it is replaced, removed or deleted; the retention sweep drops the copies no
  hold covers any more.
- `workflows` needs this module (`Provides.Offers`), so what this one
  asks of it is set late (`UseWorkflows`).
- Locks are taken in this order: the holds, the data set, its filler. A
  workflow's new owner is stored in one transaction with `Connect`, so an
  owner read under the filler's lock (`Reattach`) is the current one.
- Nothing of a data set is indexed for search.
