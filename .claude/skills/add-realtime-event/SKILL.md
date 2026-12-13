---
name: add-realtime-event
description: Make a change in Aiyori reach other people's browsers live - outbox event in the same transaction, Centrifuge channel, TanStack Query invalidation. Use when a change must appear on other screens without reload.
---

# Add a realtime event

The browser never polls. A realtime message only says *what changed*; the
client refetches through REST, so permissions are checked in one place
(`docs/explanation/architecture.md`, section Realtime;
`internal/realtime/realtime.go` for the server side).

1. **Event.** Name it in the past tense, prefixed by its owner
   (`message.posted`, `import.updated`), as a constant of the package that
   owns the change: `internal/modules/<name>/events.go` for a feature
   module (ADR 0018), `internal/chat/events.go` and the like for the core.
   Give it identifiers only, never text.
2. **Commit it with the change.** The postgres store writes it in the change's
   transaction through `internal/outbox`'s `Writer` (`events.Write(ctx,
   outbox.Live(topic, type, payload))`, as
   `internal/modules/imports/internal/postgres/store.go` does), which wakes
   the relay after the commit; a module gets the writer from `module.Core`
   (`Events`) in its `wire/module.go`. Test with `outboxtest`.
3. **Topic.** `chat.ChannelTopic(id)` for everyone who may read a
   conversation, `chat.UserTopic(id)` for one person, `chat.PublicChannels`
   for everyone. A module uses these; it adds no topic of its own.
   `subscribeRule` in `internal/realtime/realtime.go` decides who may follow a
   topic; a new kind of topic is a change of the core, with a rule there
   and a case in its test, including that an outsider is refused.
4. **Client.** Map the event to the query keys it makes stale in each
   feature that shows its state, in its
   `web/src/features/<feature>/realtime.ts`, which its manifest names
   (`realtime`); the keys of every feature refetch. Name the Go constant
   with the type `EventType`, a name `Event…` or a doc comment that calls
   it a realtime event, and run `make generate`: `serverEvents.gen.ts`
   then lists it. Never put the event's data into the cache.
   A page follows a topic with `useTopic`.
5. **Mock.** Emit the event from the mock with `mockRealtime.emit` where
   someone else's change would cause it (the feature's
   `web/src/features/<feature>/mocks/`).
6. **Tests.** The store's or the service's test: the event, its topic and
   that it commits with the change. Web: the event's row in
   `web/src/realtime/everyEvent.test.ts` with its exact keys (the test
   fails until it has one), its row in the table of
   `docs/explanation/frontend.md` (Realtime), the keys of its variants
   (no channel, a thread reply) in `web/src/realtime/realtime.test.tsx`,
   and the page updating on the mock event.

## Done when

```sh
make lint test
```

passes.
