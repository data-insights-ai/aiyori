# reminders

A person's reminders: of a message they may read, of a text, or both, at
a time; marked due when it comes, until done or snoozed. A person's
reminders are their own; nobody else reads them, admins included.

| Path | Holds |
|---|---|
| `*.go` | the root, the facade the memory, assistant and workflows modules call: `Service` (`service.go`) with the reminders (`reminders.go`: `Remind`, `RemindFor`, `RemindOf`, `RemindFromWorkflow`, `DropReminder`), the round (`due.go`: `RunDue`), a person's data and the Later page's due count (`personal.go`: `DueCount`), ports in `ports.go` (`Store`, `Chat`, `Accounts`), errors and events |
| `internal/postgres/` | `Store` on the schema `reminders`; migrations, its logins' rights (`rights.txt`, `rights-work.txt`), sqlc queries, generated `gen/` |
| `internal/httpapi/` | the operations of `api/modules/reminders.yaml` (tag `schedule`) and the module's personal data (`Personal`: `reminders`, `StageActing`) |
| `reminderstest/` | an in-memory fake of `Store` and `Harness`, the service on the real chat service on `chattest`, for its tests |
| `wire/` | the module's composition root: `REMINDERS_INTERVAL`, the round in the api, the service in the api and the work role, offered to the memory, assistant, scheduled messages and workflows modules (`Offers`); `wire/wiretest` builds it on `reminderstest` |

- Assistants (`RemindFor`), the memory module (`RemindOf`, for action
  items) and workflows (`RemindFromWorkflow`) set reminders for a person;
  each is that person's, checked as theirs, and keeps who set it
  (`SetBy`). An assistant's and a workflow's count toward the person's
  own bound and their setter's (`MaxPerAssistant`, `MaxPerWorkflow`), an
  action item's toward the items' own (`MaxItemReminders`). A module
  that may ask twice (a retried job) fixes the reminder's id first
  (`NewReminder.ID`) and gets the one it set.
- The round (`RunDue`, every `REMINDERS_INTERVAL` in each api instance)
  marks due reminders under `FOR UPDATE SKIP LOCKED` and writes their
  events and a `notify.Request` each to the outbox in the same
  transaction, so each is told once.
- Every change sends `reminders.changed` with identifiers only to the
  person's own topic (`chat.UserTopic`).
- Compliance exports and deletes a person's reminders (`AllOf`,
  `DeleteAllOf`; `docs/adr/0016-retention-and-personal-data.md`).

`Accounts` is answered by the identity service and `Chat` by the chat
service; the module reads no other schema.
