# 0007 PostgreSQL and Redis

## Decision

- PostgreSQL holds all state and the background jobs (River). A job is
  enqueued in the transaction of the change that causes it.
- It also holds the positions of ADR 0032 (`chat.channel_heads`,
  `chat.channel_changes`, `chat.user_changes`, `chat.thread_heads`).
- Redis, without persistence, holds what may be lost: Centrifuge's
  broker and history, presence and typing (`internal/chat/redis`), AI
  budgets, slash-command answers
  (`internal/modules/assistant/internal/redis`), rate limits and
  passkey ceremonies. A client that missed a push refetches or calls
  `syncChanges`.
- Presence is our own: each replica keeps its connections in sorted
  sets per account, renewed every 20 seconds, so a dead replica stops
  counting within a minute. A person is away five minutes after their
  last activity. Centrifuge knows only presence per subscription.
  Assistants have none, or every `<@here>` would wake them.
- The image is `redis:8.12`; Valkey can replace it.

## Alternatives

- **Only PostgreSQL**: rho-kit's multi-replica Centrifuge backend is
  Redis, and AI budget checks would load the database.
- **Jobs on Redis**: a job and its cause could not commit together.
- **NATS JetStream**: more than one server needs.
