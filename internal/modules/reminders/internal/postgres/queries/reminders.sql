-- name: InsertReminder :exec
INSERT INTO reminders.reminders (id, user_id, channel_id, message_id, text, remind_at, created_at, set_by, for_item)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: Reminder :one
SELECT * FROM reminders.reminders WHERE user_id = $1 AND id = $2;

-- name: ReminderForUpdate :one
SELECT * FROM reminders.reminders WHERE user_id = $1 AND id = $2 FOR UPDATE;

-- name: UpdateReminder :execrows
UPDATE reminders.reminders SET text = $2, remind_at = $3, due_at = $4 WHERE id = $1;

-- name: DeleteReminder :exec
DELETE FROM reminders.reminders WHERE id = $1;

-- name: RemindersOf :many
-- channels, when set, keeps a key limited to them to its channels'
-- reminders; a text reminder has no channel, so none of those. due, when
-- set, keeps the due ones (true) or those still waiting (false). By their
-- time; with continues, behind the cursor's key.
SELECT *
FROM reminders.reminders
WHERE user_id = sqlc.arg(user_id)
  AND (sqlc.narg(channels)::uuid[] IS NULL OR channel_id = ANY(sqlc.narg(channels)::uuid[]))
  AND (sqlc.narg(due)::boolean IS NULL OR (due_at IS NOT NULL) = sqlc.narg(due)::boolean)
  AND (NOT sqlc.arg(continues)::boolean OR (remind_at, id) > (sqlc.arg(after_at)::timestamptz, sqlc.arg(after_id)::uuid))
ORDER BY remind_at, id LIMIT sqlc.arg(row_limit);

-- name: CountReminders :one
SELECT count(*)::integer FROM reminders.reminders WHERE user_id = $1 AND NOT for_item;

-- name: CountItemReminders :one
SELECT count(*)::integer FROM reminders.reminders WHERE user_id = $1 AND for_item;

-- name: MarkRemindersDue :many
-- Marks pending reminders whose time came due, by the database's clock,
-- earliest first; SKIP LOCKED as for messages, so each falls due once.
UPDATE reminders.reminders SET due_at = now()
WHERE id IN (
    SELECT id FROM reminders.reminders
    WHERE due_at IS NULL AND remind_at <= now()
    ORDER BY remind_at LIMIT sqlc.arg(max_items)
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: CountRemindersSetBy :one
-- Pending ones only: a due one stays until its person deals with it.
SELECT count(*)::integer FROM reminders.reminders WHERE set_by = $1 AND due_at IS NULL;

-- name: CountDueReminders :one
-- channels, when set, counts only a key's channels (ADR 0009); a text
-- reminder has no channel, so none of those then.
SELECT count(*)::integer FROM reminders.reminders
WHERE user_id = sqlc.arg(user_id) AND due_at IS NOT NULL
  AND (sqlc.narg(channels)::uuid[] IS NULL OR channel_id = ANY(sqlc.narg(channels)::uuid[]));

-- name: AllRemindersOf :many
-- A person's export reads them in full (bounded by MaxReminders and
-- MaxItemReminders); deleting the account deletes them
-- (docs/adr/0016-retention-and-personal-data.md).
SELECT * FROM reminders.reminders WHERE user_id = $1 ORDER BY id;

-- name: DeleteRemindersOf :exec
DELETE FROM reminders.reminders WHERE user_id = $1;
