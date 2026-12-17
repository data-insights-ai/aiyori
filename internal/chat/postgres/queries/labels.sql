-- name: InsertLabel :exec
INSERT INTO chat.labels (id, name, created_at) VALUES ($1, $2, $3);

-- name: RenameLabel :execrows
UPDATE chat.labels SET name = $2 WHERE id = $1;

-- name: Label :one
SELECT * FROM chat.labels WHERE id = $1;

-- name: LabelForKeyShare :one
-- Putting a label on a channel holds the label so; deleting it, which
-- locks it FOR UPDATE, waits for that or is seen by it.
SELECT * FROM chat.labels WHERE id = $1 FOR KEY SHARE;

-- name: LabelForUpdate :one
SELECT * FROM chat.labels WHERE id = $1 FOR UPDATE;

-- name: Labels :many
SELECT * FROM chat.labels ORDER BY lower(name), id;

-- name: LockLabels :exec
-- Creating a label counts the labels under this lock, so two creates at
-- once cannot both pass the cap.
SELECT pg_advisory_xact_lock(hashtextextended('chat.labels', 0));

-- name: CountLabels :one
SELECT count(*)::integer FROM chat.labels;

-- name: TakeLabelOff :many
-- Takes a label off every channel and names them, before the label goes.
DELETE FROM chat.channel_labels WHERE label_id = $1 RETURNING channel_id;

-- name: DeleteLabel :execrows
DELETE FROM chat.labels WHERE id = $1;

-- name: AddChannelLabel :execrows
INSERT INTO chat.channel_labels (channel_id, label_id, added_at) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: RemoveChannelLabel :execrows
DELETE FROM chat.channel_labels WHERE channel_id = $1 AND label_id = $2;

-- name: LabelsOfChannel :many
SELECT l.* FROM chat.labels l
JOIN chat.channel_labels cl ON cl.label_id = l.id
WHERE cl.channel_id = $1
ORDER BY lower(l.name), l.id;
