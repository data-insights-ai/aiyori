-- Marks the conversations that have 100 members or more today as large
-- (00026), with a head for one that has none, in a transaction of its
-- own. The members of every conversation are counted first, into a
-- result of its own (MATERIALIZED), and only then are the heads marked:
-- so a head is locked for the moment of its update and not while the
-- count runs, and the release still serving goes on posting. A head a
-- post holds is waited for a few seconds at most; then the migration
-- fails without a change and is run again. Their members are told both
-- ways for a token lifetime from here, which is what a deploy needs: its
-- connections come back and get the head topics as they connect.

-- +goose Up
SET LOCAL lock_timeout = '5s';

WITH counted AS MATERIALIZED (
    SELECT m.channel_id FROM chat.members m
    GROUP BY m.channel_id HAVING count(*) >= 100
)
INSERT INTO chat.channel_heads (channel_id, large, large_since)
SELECT c.channel_id, true, now() FROM counted c
ON CONFLICT (channel_id) DO UPDATE SET large = true, large_since = now()
WHERE NOT chat.channel_heads.large;
