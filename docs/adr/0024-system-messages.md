# 0024 System messages

## Context

Members read a channel's history with lines for joins, leaves, adds,
removals and channel changes; they do not read the audit log.

## Decision

- A system message is a row in `chat.messages` with a `system` record
  `{kind, userId, from, to}` (`messages_system`), never in a thread,
  without a version and so without text: search, the semantic index,
  link previews and assistants never see one. The author made the
  change; `userId` names who was added or removed. A channel passing to
  a new owner because the account that alone owned it was deleted is an
  `added` record with `owner: true`, authored by that account, which the
  API shows as kind `owner`: the store's check on the kinds and the
  release before stay as they are. Retention, deletion,
  legal holds and exports treat it as the author's message.
- `chat.PostSystem` writes it in the change's transaction: `addMember`,
  `insertMembers`, a linked group's join, `RemoveIn`, `UpdateChannel`,
  and the erasure of an account (`records.EraseMember`), which hands its
  channels over or archives them.
  Direct conversations get none.
- **`agentGrant`** (ADR 0040): a channel's owner set what an agent that
  is no member reads there when it is asked. `userId` names the agent,
  `to` the grant as `InvocationGrant` names it (`ids`, `message`,
  `thread`, `conversation`, with `+documents` when it reads documents too; empty
  for the default again). `chat.PostAgentGrant` writes it for the
  invocations module, which checked the caller, right after that
  module stored the grant; a direct or group conversation gets none,
  since its people decide by their yeses. It is a channel change for
  the history, like a rename: the conversation's banner names the
  agents that read more than the asking message.
- No `message.posted`: the change's own event (`member.added`,
  `member.removed`, `channel.updated`) makes readers refetch.
- Unread counts, last activity, statistics and filtered search leave it
  out. Replies, reactions and edits get 409 (`ErrSystemMessage`).
- The web app hides joins and leaves when `joinLeave` is off.

## Consequences

- `Message` and `ExportedMessage` carry `system`.
- A hold on a custodian covers channels they only joined.
- Mattermost imports skip `system_*` posts (`internal/modules/imports`).
