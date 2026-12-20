# Notifications

## Overview

- Notifications, their preferences, do not disturb and the inbox are a
  core, `internal/notify`, between identity and chat: `identity` ←
  `notify` ← `chat` ← `assistant`. Producers depend on notify, notify on
  none of them.
- A producer writes a `notify.Request` into the outbox in its change's
  transaction, so a notification exists exactly when the change
  committed, a failed delivery is retried, and the request id keeps it
  to one per recipient.
- Recipients are checked at delivery, not at the change, so nobody
  hears of a conversation they can no longer read. Assistants and
  service accounts are never recipients.
- `<@channel>` and `<@here>` create no notification rows, which would be
  one per member per message; they move counters the channel list
  shows (ADR 0032).
- Direct messages and thread replies keep no notification: chat's read
  positions already hold what is unread, and a second record drifts.
  The inbox and the bell list them from chat; notify still decides who
  is alerted.
- The reactions to a person's own message are one notification per
  message that follows chat's reactions: a new reaction makes it
  unread again, the last one taken back removes it. It shows in
  Activity but counts toward no badge, and pushes only when the person
  chose so, folded over a few minutes.
- Every other notification is kept, with why it did not alert. Do not
  disturb holds back alerts, not the inbox. Push and the email digest
  carry no message text (ADR 0006).
- Others see only whether a person does not want to be disturbed, not
  until when, their hours or time zone.
- A producer names its own sources and says in the request what notify
  needs of them, so a new producer changes neither notify nor its
  schema.
- The inbox is an API operation (`getInbox`), so an agent learns what
  needs a person in one call.

## Alternatives weighed

- **Chat calls notify after the commit**: a crash between the two loses
  the notification.
- **Notify inside chat's transaction**: one module would write another's
  schema (ADR 0001).
- **River jobs in the `work` role**: the outbox gives the same guarantee
  for a small ordered write, and its relay runs in the api.
- **Notifications computed when read**: mentions, reminders and
  assistants share no table to compute from, and the alert decision at
  arrival would be lost.
