-- Whether a conversation is large (ADR 0032): from 100 members its
-- members are told how it stands once, on the conversation's head topic,
-- instead of each on their own; it is small again below 80, so one that
-- hovers around a number does not switch with every member. The flag is
-- set with the member that crosses the number, in that change's
-- transaction (SizeChannel), under the head's lock.
-- - large_since is when it last became large: for one token lifetime
--   from then its members are told both ways, until every connection has
--   the head topic.
-- A person's large conversations are found from their memberships and
-- each head's key, so the flag needs no index. 00027 marks the
-- conversations that are large today, apart from this one, so the table
-- lock that adding the columns takes lasts milliseconds; it waits at most
-- a few seconds behind a running query and otherwise fails without a
-- change. The release before reads and writes none of this, and a member
-- it adds or removes moves no flag until the next one this release adds
-- or removes.

-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE chat.channel_heads ADD COLUMN large boolean NOT NULL DEFAULT false;
ALTER TABLE chat.channel_heads ADD COLUMN large_since timestamptz;
GRANT UPDATE (large, large_since) ON chat.channel_heads TO aiyori_app;
