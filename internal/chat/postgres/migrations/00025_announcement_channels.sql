-- Announcement channels. A channel's posting mode says who writes
-- messages in it: everyone who is a member ('everyone'), or in an
-- announcement channel only its owners, admins and posters, while its
-- other members ("readers") react and reply in threads as
-- reader_reactions and reader_replies allow. A direct conversation stays
-- 'everyone'. The release before reads neither column and lets every
-- member post, which a rollback brings back; the poster lists stay.
--
-- channel_posters lists a channel's posters: accounts (people,
-- assistants, service accounts) and groups of the groups module, whose
-- people post through them. A group id has no foreign key, as chat never
-- reads that schema; the groups module tells chat when a group goes
-- (grouplinks.Forget), and an erased account's rows go with its personal
-- data (ErasePersonal).

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.channels
    ADD COLUMN posting_mode text NOT NULL DEFAULT 'everyone' CHECK (posting_mode IN ('everyone', 'announcement')),
    ADD COLUMN reader_reactions boolean NOT NULL DEFAULT true,
    ADD COLUMN reader_replies boolean NOT NULL DEFAULT true,
    ADD CONSTRAINT channels_posting_direct CHECK (posting_mode = 'everyone' OR kind <> 'direct');
GRANT UPDATE (posting_mode, reader_reactions, reader_replies) ON chat.channels TO aiyori_app;

CREATE TABLE chat.channel_posters (
    channel_id uuid NOT NULL REFERENCES chat.channels (id) ON DELETE CASCADE,
    poster_id  uuid NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('account', 'group')),
    added_at   timestamptz NOT NULL,
    PRIMARY KEY (channel_id, poster_id)
);
CREATE INDEX channel_posters_poster ON chat.channel_posters (poster_id);
GRANT SELECT, INSERT, DELETE ON chat.channel_posters TO aiyori_app;
-- The work role writes assistants' answers and checks that their author
-- may still post there (chat.Service.mayWrite).
GRANT SELECT ON chat.channel_posters TO aiyori_work;
