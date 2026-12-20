# scheduledmessages

Messages held to post later as their author: a person's at a set time,
and those a person's own service account (their AI tool) proposes, when
its owner sends them; and the summary of the Later page. A person's
scheduled messages are their own, and a proposal its owner's and its
account's; nobody else reads them, admins included.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (`service.go`) with scheduling, changing and cancelling messages (`scheduled.go`), the round that sends the due ones as their authors (`sending.go`: `RunDue`), proposals (`proposals.go`: `Propose`, `DiscardProposal`, `DropStaleProposals`) and their sending as the account (`proposalsending.go`: `SendProposal`, `SettleProposals`), a person's data (`personal.go`), the Later page's summary over the drafts and reminders modules (`summary.go`: `Summary`, with the ports `Drafts` and `Reminders`), the messages' types (`messages.go`), ports in `ports.go` (`Store`, `Chat`, `Uploads`, `Accounts`), errors and events |
| `internal/postgres/` | `Store` on the schema `scheduledmessages`; migrations, the api login's rights (`rights.txt`), sqlc queries, generated `gen/` |
| `internal/httpapi/` | the operations of `api/modules/scheduledmessages.yaml` (which declares the tag `schedule` the drafts', reminders' and assistant tasks' operations share; a message's text gets a post's `x-body-limit`), `getScheduleSummary`, and the module's personal data (`Personal`: `scheduledMessages`, `messageProposals`, `StageActing`) |
| `scheduledmessagestest/` | an in-memory fake of `Store` and `Harness`, the service with the drafts and reminders services on the real chat service on `chattest`, for its tests |
| `wire/` | the module's composition root: `SCHEDULED_MESSAGES_INTERVAL`, the round in the api, the service on the drafts and reminders modules it needs (`Needs`); `wire/wiretest` builds it on `scheduledmessagestest` |

- When it is due, a message is posted through `messages.Service.Post` as
  its author, with the checks a post has then. Identity rebuilds the
  author from the key the message was made with
  (`identity.Service.PrincipalOf`), so a post never outlives the key that
  asked for it. A message that cannot be posted is kept as `failed` with
  its reason.
- The round (`RunDue`, every `SCHEDULED_MESSAGES_INTERVAL` in each api
  instance) claims one due row at a time under `FOR UPDATE SKIP LOCKED`
  with a lease, and posts it with an id fixed at the first claim. Chat's
  post is idempotent on that id (`chat.NewMessage.ID`), so a retry posts
  once. How that id orders against other messages:
  `internal/chat/README.md`.
- The table is the queue, so editing, moving and cancelling a message are
  plain row changes.
- Every change sends `scheduled-messages.changed` with identifiers only
  to the person's own topic (`chat.UserTopic`).
- Compliance exports and deletes a person's scheduled messages (`AllOf`,
  `DeleteAllOf`; `docs/adr/0016-retention-and-personal-data.md`).

`Accounts` is answered by the identity service, `Chat` by the chat
service, `Drafts` and `Reminders` by those modules; the module reads no
other schema.

## Proposals

- Only a person's own service account proposes (`identity.User.OwnerID`
  of a `KindService` account, read through `Accounts.Me`), where it may
  post now; at most `MaxProposals` wait per account. The round drops one
  older than `ProposalMaxAge` (7 days) and those of a disabled account
  (`DropStaleProposals`). The owner when it
  proposed is kept and alone lists, sends and discards (as kind `message`
  of notify's `/proposals`: `Waiting`, `Accept`, `Reject`); the account
  reads and takes back its own.
- Sending checks that the owner may still use the account as issuing it
  a key would allow (`Accounts.MayUseOwn`) and reads the conversation
  (`Chat.CanRead`), rebuilds the account with the key it proposed with
  (`authorOf`, as the round does) and checks that it still has that
  owner. It then claims the row by the database's clock (`message_id`,
  `edited`, `claimed_until` for the lease, `ClaimProposal`), posts as
  the account under that id within half a lease counted from before the
  claim (the claim and a retry's questions to chat included), and deletes the row
  only once chat has the message; a second send while one holds it is a
  conflict. A refused post is a conflict and releases the claim and its
  id. A send whose outcome is unknown (a crash, a timeout) keeps both
  until the claim lapses, when no attempt under it can still commit.
  Then the next send, or the round (`Round`: `SettleProposals` after
  `RunDue`), asks chat for that id (`PostedBy`): a message posted is the
  send's (the row goes, and whichever of them deleted it audits the send, with
  the first send's `edited`), anything else takes a new id. So a proposal is posted once,
  and its message id is never older than the attempt that posts it, by
  at most half a lease: it sorts and counts as unread by when it was
  posted.
- A send is in the audit log (`message_proposal.sent`, through the
  `Audit` port, `WithAudit`): by the owner, with the account, the
  proposal and whether the text posted was their edit; one the round
  finds posted too, by the owner without a key.
- Every change sends `proposals.changed` to the owner's topic.
