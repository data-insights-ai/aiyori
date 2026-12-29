# Realtime and sync

The decision is [ADR 0032](../adr/0032-realtime-and-sync.md); this page holds how it works and why.

A subscription per conversation costs a subscribe, an authorization
query and a refetch per conversation and event. Without an operator
setting, the design has to hold for a person in 3,000 conversations, a
conversation of 100,000 members, tens of thousands of reconnects after
a deploy, and API keys and agents without a connection. Slack,
Discord, Matrix and Teams do it alike: clients pull positions, a push
only says where to look, and large conversations lose typing, exact
counts and broad mentions.

## Positions

- **Each conversation has a position**, `chat.channel_heads.seq`. Every
  change (a message posted, edited or deleted, a reaction, a pin, a
  member) takes the next number as the last statement of its
  transaction; the row lock lasts to the commit, so numbers follow
  commit order without gaps. The head also keeps `last_msg_seq` (newest
  message in the channel, not a reply kept in its thread),
  `last_broadcast_seq` (newest broadcast mention) and `last_meta_seq`
  (newest change of name, settings or members).
- **A thread has a position** in its own row, `chat.thread_heads`,
  written after the head. A change locks message, head and thread in
  that order, so a reply and a closing answer never deadlock.
- **The change log** `chat.channel_changes` holds per position the kind
  of change and the message and thread it names, identifiers only.
  `listChannelChanges` returns what came after a position; realtime
  events carry their position.
- A module that tells a conversation from its own store (link preview,
  record entry, webhook, retention rule, MLS commit) takes the position
  through the outbox the core hands it, last in a short transaction,
  several conversations in id order. Only chat decides who beyond the
  conversation's topic is told; the outbox strips those headers from
  other writers.
- **Unread** is `last_msg_seq > members.read_seq`. Only then does the
  list read messages: whether a channel has any from others, a count up
  to 100 for a direct conversation. Mentions are their own rows. A
  difference of positions is no count. Posting moves the author's read
  position when they had read everything before.
- **A person has no counter.** `syncChanges` returns since a cursor the
  conversations whose head moved, followed threads whose position moved
  (none after a reset) and personal changes (`chat.user_changes`). The
  cursor is `pg_snapshot_xmin` with the database's epoch (a row joined
  with the cluster's system identifier, so a restored dump is another
  database): nothing older is still running, so nothing is missed. A
  cursor of another epoch or older than the log gets `reset`.
- The change logs keep 30 days, pruned in batches that lock no head.
  They hold no text and no author, so legal holds ([Legal holds and eDiscovery](../explanation/legal-holds.md)) and erasure
  (ADR 0016) skip them; an encrypted channel's positions are metadata
  the server sees anyway (ADR 0006).
- Browsers, API keys and MCP use `syncChanges`; a key limited to
  channels gets it for those. `listMyChannels` takes up to 100 ids,
  `listMyThreads` up to 100 first messages.

## Pushes

| Topic | Subscribed | Carries |
|---|---|---|
| `user:<id>` | by the server on connect | at once: personal mention, alert, notification, membership, read position; `channel.advanced` for each **small** conversation |
| `head:<channel>` | by the server, for the person's **large** conversations | the positions, at most once in two seconds |
| `channel:<id>` | by the browser, for the conversation on screen | every change, typing included |

- A push carries identifiers and positions. The browser asks
  `syncChanges` at most once a second and refetches by id what the head
  does not carry ([frontend](frontend.md)).
- Who does not look at a conversation is told only when its list entry
  changes: one of the three positions moved, or a message was deleted
  or expired. Reactions and edits go to `channel:<id>` alone. A
  thread's followers get `thread.advanced` on a reply or closing answer.
- A proposal whoever posts in a conversation decides (a suggested
  document edit, a workflow's first write, an entry of the record) is
  `proposals.changed` on `channel:<id>` and, in a small conversation,
  on each member's `user:<id>`. A large one's members are not told one by
  one: **Waiting for you** reads its list whenever it opens and follows
  the conversations of what it lists.
- **A conversation is large from 100 members** and small again below
  80, decided in the transaction of the member change; no setting.
  Below 100 each list-entry change goes at once to every member's
  `user:` topic, at most 99 publishes, uncoalesced: a frame costs no
  request, and the browser bounds a member's requests (limit 600 a
  minute). From 100 it goes once to `head:<channel>`, the first change
  at once, then the latest every two seconds.
- `head:<channel>` is published for small conversations too, for keys
  limited to channels.
- A conversation that grows past 100 keeps the per-member push for one
  token lifetime; members added meanwhile are told on the head only.
- When a person joins a large conversation, every replica subscribes
  its own connections of the account, then checks the membership and
  ends the subscription if it is gone. A connection's head topics are
  read again after registering and after each token refresh. Telling
  between replicas is not acknowledged; the next token refresh repairs
  a miss.
- The position waiting for its two seconds lives in the relaying
  replica; a dying replica loses it until the next change or sync.
- A connection holds at most 1,000 `head:` topics, the most recently
  read (`ClientChannelLimit` 1,100), and 50 subscriptions of its own;
  more are refused. A page with messages of other conversations follows
  those of its first 40 rows.
- `<@channel>` moves `last_broadcast_seq`: one publish at any size.
  `<@here>` is a personal mention of each member online, at any size:
  a broadcast would reach those offline too.
- A change of a conversation's name or settings moves `last_meta_seq`:
  one message to the relay, however many members.
- `directory` and `public-channels` name the person or channel that
  changed.

## Fan-out and reconnecting

- A change writes one outbox message. The relay publishes it on
  `channel:<id>` and, if the list entry changed, on `head:<channel>`
  and, for a small conversation, on each member's `user:<id>`, reading
  members at send time (as [Notifications](../explanation/notifications.md)). Pushes carry their position, so
  order does not matter. A writer never waits for the relay.
- Every topic keeps its last 64 messages for five minutes in Redis
  (Centrifuge recovery), typing and presence aside; later, the client
  refetches or calls `syncChanges`.
- Opening a connection reads identity (token still valid, guest or not)
  and chat (large conversations) side by side. A role change
  reconnects the account.
- A replica admits 200 connections a second, bursts of 200
  (`WithConnectRate`), and per account 5 a second, bursts of 20
  (`WithConnectRatePerUser`), after the token check and before the
  connect policy; the rest get 111 and retry after backoff.
- On shutdown a replica ends its connections spread over five seconds
  (`Node.Drain`), half of Docker's ten-second kill timeout.

## Access

- Removing a member ends their `channel:` and `head:` subscriptions.
  Making a channel private ends every `channel:` subscription and each
  replica ends non-members' `head:` subscriptions, or all of them when
  chat does not answer.
- A publish may cross a subscription's end by milliseconds; it reveals
  a known position or a message id the API refuses.
- Each token refresh, at most ten minutes apart, resets the
  connection's `head:` topics to the person's large conversations.
- A key limited to channels has no `user:` topic; it gets
  `head:<channel>` for each of its channels.

## Presence and typing

- A browser names up to 200 people it shows (`watchPresence`) and hears
  only their presence, status and do not disturb. A caller without a
  connection uses `listPresence` for up to 200.
- Visibility, checked when the list is named and at each token
  refresh: presence of those who share a conversation, status of
  anyone, do not disturb of anyone except to a guest; a guest sees only
  those it shares a conversation with, a key limited to channels only
  within them. Who appears offline is offline to all others.
- Each replica collects people whose state changed, once a second reads
  up to 1,000 states and sends them on its own Redis channel; every
  replica tells its watching connections what they may see. States, not
  differences: the next batch repairs a lost one. Centrifuge's node bus
  is not used, as it is unordered and drops when full.
- Typing goes to `channel:<id>` and is not sent in a large
  conversation; the call succeeds anyway.

## Consequences

- The sync cursor is the oldest transaction of the cluster: one left
  open anywhere makes clients read the same changes again until it
  ends. Aiyori's logins end theirs (api five minutes, work 20, 30
  seconds idle; `deploy/compose/postgres/init.sql`), and a cluster
  serves one deployment (`deploy/OPERATIONS.md`, "Database access for
  an operator"). Nothing is missed; work repeats.
- One conversation takes a few hundred changes a second, as each waits
  for the commit before it. A reaction storm in an all-hands channel
  would need reactions taken out of the head's lock, batched.
- A person in more than 1,000 large conversations hears of the rest
  only from `syncChanges`.
- One Redis carries the pushes; beyond it rho-kit's backend shards the
  broker.

## Alternatives weighed

- **A subscription per conversation**: 3,000 per connection; Centrifuge
  allows 128 by default, and each reconnect repeats them.
- **A push to each member always**: 100,000 publishes per message in a
  company-wide channel.
- **A row per recipient and message** (Zulip): as many writes; large
  conversations would need a second path merged on read, which is then
  the only path needed.
- **A counter per person**: locked for each recipient in the writer's
  transaction, or written by a worker per member.
- **One global sequence**: numbers are taken before commit, so a reader
  passes one that appears later.
- **One topic for all large public conversations**: every connection
  gets every large channel, and private channels, guests and limited
  keys need another path.
- **Event sourcing**: the state stays relational; the logs name what
  changed in it.
