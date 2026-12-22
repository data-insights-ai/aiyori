# Code tour: one message

This page follows one chat message from the browser that sends it to the
browser of another member who has the channel open. Each step names the
file and the function where it happens, so you can read along. Why it is
built this way: [Architecture](architecture.md), section Realtime.

The path in short: the composer posts the message to the API; chat
stores it and writes an event into the outbox in the same transaction;
after the commit the relay publishes the event on the channel's
Centrifuge topic; the other browser hears it and fetches the newest
messages through the API again.

## 1. The browser sends it

The composer (`web/src/features/chat/composer/Composer.tsx`) keeps the
text in `useDraft` (`web/src/features/chat/composer/useDraft.ts`), which
sends through `useOutgoing`
(`web/src/features/chat/composer/sending/outgoing.ts`). That calls the mutation
`usePostMessage` in `web/src/features/chat/queries.ts`: it posts to
`/channels/{channelId}/messages` with the client generated from the
contract (`api.POST`). An encrypted channel takes another branch here and
posts ciphertext (ADR 0006); this tour follows a plain channel.

## 2. The API routes it to chat

The operation is `postMessage` in `api/core.yaml`. `make generate` turns
the contract into `internal/api/api.gen.go`, whose strict server calls
one method per operation. `routes` in `internal/app/routes.go` builds
that server from the cores' and modules' handlers (`api.Assemble`) and
puts the middleware around it: identity's session or API key check
(`identityhttp.Authenticate`), which places the caller in the context
(`identity.PrincipalFrom`), the scopes the contract derives, and the
rate limits.

The handler is `Handlers.PostMessage` in
`internal/chat/httpapi/messages.go`. It only translates: the request body
becomes a `chat.NewMessage`, and it calls the messages part.

## 3. The chat service checks and composes the post

`Service.Post` in `internal/chat/messages/messages.go` does the work in
`post`:

- `posted` returns the message when a post with the same id exists
  already, so a retry posts once.
- `postable` checks that the caller may post here: it goes through
  `Kernel.AccessTo`, chat's one access check for a channel
  (`accessTo` in `internal/chat/service.go`), and the channel's posting
  mode
  (`internal/chat/postable.go`).
- `mentions.Mentioned` reads who the text mentions
  (`internal/chat/mentions`), and the asker decides which assistants
  the message asks.
- The message gets a UUIDv7 id: order and unread go by id.

## 4. One transaction: the message, its event and the outbox entry

Everything that changes runs in `Kernel.InTx`
(`internal/chat/kernel.go`), which is `Service.inTx` in
`internal/chat/events.go`: it opens a transaction on the store and hands
the function an `Events` collector.

Inside it, `insertPosted` checks once more that the author is still a
member, stores the row (`Store.InsertMessage`) and adds the event
`message.posted` for the topic `channel:<id>` (`chat.MessageEvent`,
`chat.ChannelTopic`). The same transaction attaches the files, records
the mentions, asks notify to tell people (`notices.Posted` in
`internal/chat/notices`) and opens the answers of asked assistants.

When the function returns, `Events.flush` hands each event to
`Store.Emit` in `internal/chat/postgres/store.go`. Emit gives the event
the conversation's next position (`seq`), works out who beyond the
channel's topic must be told (`changes.Headers`, in
`internal/chat/changes`), and writes the entry through the outbox
`Writer` of `internal/outbox/outbox.go` (`Writer.Write` with
`outbox.Live`): topic `outbox.Realtime`, routing key `channel:<id>`, and a
payload of identifiers only, for example
`{"type":"message.posted","channelId":"…","messageId":"…","seq":7}`.
Notify's request goes into the same outbox under `outbox.Notify`
(`Store.Notify`, with `outbox.Notification`).

Because the entry is written in the transaction of the change, both
commit or neither does: there is no message without its event and no
event without its message. The writer writes only in a transaction,
and after the commit it wakes the relay: `newWriters` in
`internal/app/outbox.go` builds it with the relay's wake.

The HTTP response returns the new message to the sender, whose browser
updates its own pages (`useChannelChanged`, called in `onSuccess`).

## 5. The relay publishes it

The relay is rho-kit's outbox relay, built by `newRelay` in
`internal/app/outbox.go` on a connection pool of its own. It claims
committed entries and publishes them, those of one routing key in their
order (`outbox.PublishKey`), different keys at once. `outboxRoutes` sends each
entry by its topic: realtime events to the realtime publisher,
notification requests to notify's `fanout.Service.Deliver`. A publish
that fails is tried again, so an event may arrive twice; it carries only
identifiers, so a second copy costs a refetch, nothing more.

## 6. Realtime publishes it on Centrifuge

`publisher` in `internal/app/serve.go` builds the `realtime.Publisher`.
`Publisher.Publish` in `internal/realtime/publishing.go` publishes the
payload on the entry's routing key, the Centrifuge channel
`channel:<id>` (`KitNode.Publish`). Then it hands the entry to the
modules that hear it as River jobs (`hearings.hand` in
`internal/app/modules.go`; link previews, integrations, web push) and
tells the members who do not have the channel open on their own topics
(`Publisher.tell` in `internal/realtime/telling.go`), so their channel
list shows the conversation unread.

Only those who may read the channel hear it: Centrifuge asks
`subscribeRule` in `internal/realtime/realtimepolicy.go` before a
connection subscribes to a topic.

## 7. Another browser hears it and refetches

A member's channel page (`web/src/features/chat/conversation/ChannelPage.tsx`)
follows the channel's topic with `useTopic` from
`web/src/realtime/useTopic.tsx`, which subscribes through the Centrifuge
client in `web/src/realtime/centrifuge.ts`.

For each event, `keysFor` in `web/src/realtime/events.ts` asks every
installed feature which queries it makes stale. Chat answers with
`chatEventKeys` in `web/src/features/chat/realtime.ts`: for
`message.posted` outside a thread, `messageKeys` names the channel's
newest page. The invalidator (`invalidatorOf` in
`web/src/realtime/invalidator.ts`) groups the keys and refetches the
newest page with `refetchNewestMessages`
(`web/src/features/chat/queries.ts`), which reads
`/channels/{channelId}/messages` (`listMessages`) and merges the page
into the cache. The message appears.

The event's data never goes into the cache. The browser reads the
message through the API, which checks again what the reader may see.

## Where to go next

- Other changes take the same path: add an event with the skill
  `add-realtime-event` (`.claude/skills/add-realtime-event/SKILL.md`).
- A module writes its events through the outbox writer the core hands it
  (`module.Core.Events`, an `outbox.Writer`), and hears the cores' events through
  `module.Provides.Hears`: `docs/adr/0018-feature-modules.md`.
- What happens to notify's request: `internal/notify/README.md`.
- Typing and presence skip the outbox: [Architecture](architecture.md).
