-- name: DemoAccountIDs :many
SELECT user_id FROM identity.demo_accounts ORDER BY created_at, user_id;

-- name: AddDemoAccount :exec
INSERT INTO identity.demo_accounts (user_id, kind, created_at) VALUES ($1, $2, $3);

-- name: LockDemoAccounts :exec
SELECT pg_advisory_xact_lock(hashtextextended('identity.demo_accounts', 0));

-- name: AnyAccount :one
SELECT EXISTS (SELECT 1 FROM identity.users);

-- name: CountDemoVisitors :one
SELECT count(*) FROM identity.demo_accounts WHERE kind = 'visitor';

-- name: EndedDemoVisitors :many
-- A visit ends with its last live session: signed out or revoked,
-- expired or idle (service.go's liveness rule).
SELECT d.user_id FROM identity.demo_accounts d
WHERE d.kind = 'visitor' AND NOT EXISTS (
    SELECT 1 FROM identity.sessions s
    WHERE s.user_id = d.user_id AND s.revoked_at IS NULL
      AND s.expires_at > sqlc.arg(now)::timestamptz AND s.last_seen_at > sqlc.arg(live_since)::timestamptz
)
ORDER BY d.created_at;

-- name: ForgetDemoVisitor :exec
SELECT identity.forget_demo_visitor(sqlc.arg(visitor)::uuid);
