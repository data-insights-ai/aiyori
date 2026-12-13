-- An assistant's answer is written on the work login, and a done answer
-- mentions the members it names in the same transaction
-- (mentions.RecordAnswer): it inserts their mentions and makes them follow
-- the thread (FollowMentioned's upsert of following alone, never a read
-- position). An answer closes once and never broadcasts, so the work login
-- needs no DELETE on mentions and nothing on broadcasts; it reads only the
-- key columns that the insert's ON CONFLICT (message_id, user_id) checks.
-- Grants only.

-- +goose Up
GRANT INSERT, SELECT (message_id, user_id) ON chat.mentions TO aiyori_work;
GRANT INSERT, UPDATE (following) ON chat.thread_reads TO aiyori_work;
