-- name: InsertAccountNotice :exec
INSERT INTO identity.account_notices (id, user_id, kind, name, previous, created_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: ClaimAccountNotices :many
-- A person's notices still to send, oldest first, locked for the
-- transaction that sends them; another worker skips them, so none goes
-- twice.
SELECT * FROM identity.account_notices WHERE user_id = $1 ORDER BY created_at, id FOR UPDATE SKIP LOCKED;

-- name: CountAccountNoticeAttempt :one
-- One more attempt at a notice; its count, none when it is gone.
UPDATE identity.account_notices SET attempts = attempts + 1 WHERE id = $1 RETURNING attempts;

-- name: DeleteAccountNotice :exec
DELETE FROM identity.account_notices WHERE id = $1;

-- name: DeleteAccountNoticesOf :exec
-- An erased account's notices.
DELETE FROM identity.account_notices WHERE user_id = $1;
