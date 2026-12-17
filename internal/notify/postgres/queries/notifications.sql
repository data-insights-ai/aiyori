-- name: InsertNotification :execrows
-- Zero rows when the request reached the recipient before. read_at is set
-- for a message the person read already (fanout.readStates).
INSERT INTO notify.notifications
    (id, recipient_id, request_id, source, channel_id, message_id, thread_root_id, actor_id, created_at, read_at, silenced_by, answer,
     subject_kind, subject_id, line, asked, link, removed, priority, news_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)
ON CONFLICT (recipient_id, request_id) DO NOTHING;

-- name: Notification :one
SELECT * FROM notify.notifications WHERE id = $1;

-- name: Notifications :many
-- The recipient's notifications older than the cursor id, newest first.
-- A direct message or a thread reply keeps none (notify.Source.Kept).
SELECT * FROM notify.notifications
WHERE recipient_id = $1 AND id < $2 AND (NOT sqlc.arg(unread_only)::boolean OR read_at IS NULL)
ORDER BY id DESC
LIMIT $3;

-- name: UnreadCount :one
-- Reactions to the person's messages show in Activity but count toward
-- no badge.
SELECT count(*)::integer FROM (
    SELECT 1 FROM notify.notifications WHERE recipient_id = $1 AND read_at IS NULL AND source <> 'reaction' LIMIT 100) unread;

-- name: MarkNotificationRead :execrows
UPDATE notify.notifications SET read_at = coalesce(read_at, sqlc.arg(at)::timestamptz)
WHERE id = $1 AND recipient_id = $2;

-- name: MarkNotificationsRead :execrows
-- Every unread notification of the recipient, or those of one
-- conversation or thread but its reactions, as MarkSeen: Activity marks
-- a reaction by its id, so one that came after its list stays.
UPDATE notify.notifications SET read_at = sqlc.arg(at)::timestamptz
WHERE recipient_id = $1 AND read_at IS NULL
    AND (sqlc.narg(channel_id)::uuid IS NULL OR channel_id = sqlc.narg(channel_id))
    AND (sqlc.narg(thread_root_id)::uuid IS NULL OR thread_root_id = sqlc.narg(thread_root_id))
    AND ((sqlc.narg(channel_id)::uuid IS NULL AND sqlc.narg(thread_root_id)::uuid IS NULL) OR source <> 'reaction');

-- name: HasUnread :one
-- Whether the recipient has an unread notification at all, or one of a
-- conversation or thread (notifications_unread).
SELECT EXISTS (SELECT 1 FROM notify.notifications
WHERE recipient_id = $1 AND read_at IS NULL
    AND (sqlc.narg(channel_id)::uuid IS NULL OR channel_id = sqlc.narg(channel_id))
    AND (sqlc.narg(thread_root_id)::uuid IS NULL OR thread_root_id = sqlc.narg(thread_root_id)));

-- name: MarkSeen :execrows
-- A conversation read up to a message: its notifications about messages
-- shown in the conversation up to that one are read. Replies wait for
-- their thread. An answer that waits for the person stays unread until
-- it goes on, and an answer that closed after the reading (news_at)
-- is news. One about a subject is about that, not the reading of its
-- message, nor are the reactions to the person's own message
-- (notify.Notification.SeenBy).
UPDATE notify.notifications SET read_at = sqlc.arg(at)::timestamptz
WHERE recipient_id = $1 AND channel_id = sqlc.arg(channel_id)::uuid AND read_at IS NULL
    AND message_id <= sqlc.arg(up_to)::uuid AND thread_root_id IS NULL AND answer IS DISTINCT FROM 'waiting'
    AND (news_at IS NULL OR news_at <= sqlc.arg(seen_at)::timestamptz)
    AND subject_kind IS NULL AND source <> 'reaction';

-- name: MarkThreadSeen :execrows
-- A thread read up to a reply: the notifications about its replies up to
-- that one are read. The same conditions as MarkSeen.
UPDATE notify.notifications SET read_at = sqlc.arg(at)::timestamptz
WHERE recipient_id = $1 AND thread_root_id = sqlc.arg(thread_root_id)::uuid AND read_at IS NULL
    AND message_id <= sqlc.arg(up_to)::uuid AND answer IS DISTINCT FROM 'waiting'
    AND (news_at IS NULL OR news_at <= sqlc.arg(seen_at)::timestamptz)
    AND subject_kind IS NULL AND source <> 'reaction';

-- name: MarkMessageGone :many
-- A deleted message ends the notifications about it, but not one about a
-- subject: the subject, as an action item, outlives its message, and its
-- producer ends the notification, by request id.
UPDATE notify.notifications SET read_at = sqlc.arg(at)::timestamptz
WHERE message_id = sqlc.arg(message_id)::uuid AND read_at IS NULL AND subject_kind IS NULL
RETURNING recipient_id;

-- name: MarkConversationGone :many
-- Leaving a conversation ends what waits for the person there, as an
-- observer's pause, but not news about a subject and no message, as that
-- a group took them in or out, which is about the membership itself
-- (notify.Gone.Ends).
UPDATE notify.notifications SET read_at = sqlc.arg(at)::timestamptz
WHERE recipient_id = sqlc.arg(recipient_id) AND channel_id = sqlc.arg(channel_id)::uuid AND read_at IS NULL
  AND (message_id IS NOT NULL OR subject_kind IS NULL)
RETURNING recipient_id;

-- name: MarkRequestGone :many
-- The person's notification of one request; UNIQUE (recipient_id,
-- request_id) finds it.
UPDATE notify.notifications SET read_at = sqlc.arg(at)::timestamptz
WHERE recipient_id = sqlc.arg(recipient_id) AND request_id = sqlc.arg(request_id) AND read_at IS NULL
RETURNING recipient_id;

-- name: Prune :execrows
-- One batch of what outlived its retention; Service.Prune repeats it.
DELETE FROM notify.notifications WHERE id IN (
    SELECT id FROM notify.notifications
    WHERE read_at < sqlc.arg(read_before)::timestamptz OR created_at < sqlc.arg(created_before)::timestamptz
    LIMIT sqlc.arg(batch)::bigint);

-- name: PruneChannel :execrows
-- One batch of a conversation's notifications older than its retention.
DELETE FROM notify.notifications WHERE id IN (
    SELECT n.id FROM notify.notifications n
    WHERE n.channel_id = sqlc.arg(channel)::uuid AND n.created_at < sqlc.arg(created_before)::timestamptz
    LIMIT sqlc.arg(batch)::bigint);

-- name: DeleteNotificationsOf :exec
DELETE FROM notify.notifications WHERE recipient_id = $1;

-- name: RequestNotification :one
SELECT * FROM notify.notifications WHERE recipient_id = $1 AND request_id = $2;

-- name: LockRequest :exec
-- Deliveries of one request at once, as two replicas may make them,
-- take turns until the transaction ends (fanout.reactionsChanged).
SELECT pg_advisory_xact_lock(hashtextextended('notify.request:' || sqlc.arg(request_id)::uuid::text, 0));

-- name: SetNotificationActor :exec
-- An entry about reactions names the latest reactor who still counts.
UPDATE notify.notifications SET actor_id = sqlc.arg(actor_id) WHERE id = sqlc.arg(id);

-- name: UnreadOf :many
-- The recipient's unread notifications, newest first: the entries about
-- reactions alone, or all others, each with its own limit.
SELECT * FROM notify.notifications
WHERE recipient_id = $1 AND read_at IS NULL AND (source = 'reaction') = sqlc.arg(reactions)::boolean
ORDER BY id DESC
LIMIT $2;

-- name: DeleteReactionEntries :execrows
-- A person's entries about reactions, of one conversation or all.
DELETE FROM notify.notifications
WHERE recipient_id = $1 AND source = 'reaction'
    AND (sqlc.narg(channel_id)::uuid IS NULL OR channel_id = sqlc.narg(channel_id));

-- name: DeleteNotification :exec
DELETE FROM notify.notifications WHERE id = $1;
