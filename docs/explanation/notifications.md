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
  hears of a conversation they can no longer read. Agents are
  never recipients.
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
- An alert read on one device closes on the others. The next push names
  the read ones and the browser closes them as it shows its own, in every browser and
  at no cost. A push that shows nothing does it sooner, but browsers
  ration those:
  - Firefox lets 8 × days^-0.8 of them through after a visit that many
    days ago (at most 16; 3 after three days), and then ends the
    subscription, so no push arrives at all.
  - Chrome spends a budget that grows with how much the site is used,
    and past it shows a notice of its own, "updated in the background".
    A visible tab or another alert makes it free.
  - Safari takes the permission of a site that sends one.

  So only Chrome's and Firefox's push services get one, at most two in
  24 hours, the next two only once the browser was opened again, and none
  three days after it was; readings in the same 15-second span share one. The
  server does not know which browser the reading came from, so that one
  may get it too.
- Others see only whether a person does not want to be disturbed, not
  until when, their hours or time zone.
- A producer names its own sources and says in the request what notify
  needs of them, so a new producer changes neither notify nor its
  schema.
- The inbox is an API operation (`getInbox`), so an agent learns what
  needs a person in one call.

## Alternatives weighed

- **A withdrawal push per conversation read**: a day's reading would
  spend Firefox's quota by the third conversation and end the push.
- **Hearing `channel.read` as a job**: readings are half of what the relay
  sends. notify already takes each one with its position, so the alerts
  cost it one lookup by key.
- **Chat calls notify after the commit**: a crash between the two loses
  the notification.
- **Notify inside chat's transaction**: one module would write another's
  schema (ADR 0001).
- **River jobs in the `work` role**: the outbox gives the same guarantee
  for a small ordered write, and its relay runs in the api.
- **Notifications computed when read**: mentions, reminders and
  assistants share no table to compute from, and the alert decision at
  arrival would be lost.
