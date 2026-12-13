# drafts

A person's drafts: the text they are writing in a channel or a thread,
kept per place until they post it or clear it. A person's drafts are
their own; nobody else reads them, admins included.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (`service.go`) with saving, reading, listing and deleting drafts (`drafts.go`), a person's data and the drafts' part of the Later page's summary (`personal.go`: `SummaryOf`), ports in `ports.go` (`Store`, `Chat`), errors and events |
| `internal/postgres/` | `Store` on the schema `drafts`; migrations, the api login's rights (`rights.txt`), sqlc queries, generated `gen/` |
| `internal/httpapi/` | the operations of `api/modules/drafts.yaml` (tag `schedule`; a draft's text gets a post's `x-body-limit`) and the module's personal data (`Personal`: `drafts`, `StageData`) |
| `draftstest/` | an in-memory fake of `Store` and `Harness`, the service on the real chat service on `chattest`, for its tests |
| `wire/` | the module's composition root: the service in the api, offered to the scheduled messages module for the summary (`Offers`); `wire/wiretest` builds it on `draftstest` |

- A draft is a post being written: it is checked as a message is
  (`chat.NormalizeMarkdown`), needs `chat:write` with a key, and a key
  limited to channels reaches only the drafts in them.
- Every change sends `drafts.changed` with identifiers only to the
  person's own topic (`chat.UserTopic`).
- Compliance exports and deletes a person's drafts (`AllOf`,
  `DeleteAllOf`), and the retention sweep deletes those not saved for
  `DRAFT_MAX_AGE` (`Expire`; `docs/adr/0016-retention-and-personal-data.md`).

`Chat` (`CanPost`) is answered by the chat service; the module reads no
other schema.
