# 0032 Realtime and sync

## Context

A subscription per conversation costs a subscribe, an authorization
query and a refetch per conversation and event. The design has to hold
for a person in 3,000 conversations, a conversation of 100,000 members,
mass reconnects after a deploy, and API keys and agents without a
connection.

## Decision

- **Clients pull positions; a push only says where to look.** Each
  conversation has a gapless position taken last in every change's
  transaction, with a log of changes by identifiers. `syncChanges`
  returns what moved since a cursor; unread is a comparison of
  positions, with no counter per person.
- **Three topics**: `user:<id>` for personal changes and each small
  conversation, `head:<channel>` for large ones, coalesced to once in
  two seconds, and `channel:<id>` for the conversation on screen. A
  conversation is large from 100 members.
- Large conversations get no typing, and `<@channel>` moves one
  position at any size.

How it works: [Realtime and sync](../explanation/realtime.md).

## Consequences

- The sync cursor is the cluster's oldest transaction: one left open
  makes clients read changes again, never miss them.
- One conversation takes a few hundred changes a second.

## Alternatives

- **A subscription per conversation**: thousands per connection.
- **A push or a row per recipient**: 100,000 writes per message in a
  company-wide channel.
- **One global sequence**: numbers taken before commit appear late.
