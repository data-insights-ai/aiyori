-- Channels follow groups (docs/explanation/user-groups.md). A channel's owner or an
-- admin links a group to it; an admin's link is a default one, which only
-- an admin removes. The group lives in the groups module's schema, which
-- chat never reads: its id has no foreign key, and an unlinked or deleted
-- group leaves no row once the groups module tells chat.
--
-- member_groups records why a member is in a channel: each linked group
-- it came through. A member with no row came by hand (or before the
-- link) and stays when it leaves its groups; one whose last row goes
-- leaves the channel. The rows go with the membership.

-- +goose Up
CREATE TABLE chat.channel_groups (
    channel_id uuid NOT NULL REFERENCES chat.channels (id) ON DELETE CASCADE,
    group_id   uuid NOT NULL,
    is_default boolean NOT NULL,
    linked_by  uuid NOT NULL,
    -- linked_as is the right linked_by linked under: admin, owner (of a
    -- public channel) or manager (a private channel's owner who manages
    -- the group), which is checked again when it may have gone.
    linked_as  text NOT NULL CHECK (linked_as IN ('admin', 'owner', 'manager')),
    linked_at  timestamptz NOT NULL,
    PRIMARY KEY (channel_id, group_id)
);
CREATE INDEX channel_groups_group ON chat.channel_groups (group_id);
CREATE INDEX channel_groups_linked_by ON chat.channel_groups (linked_by);
GRANT SELECT, INSERT, DELETE, UPDATE (is_default, linked_as, linked_by) ON chat.channel_groups TO aiyori_app;

CREATE TABLE chat.member_groups (
    channel_id uuid NOT NULL,
    user_id    uuid NOT NULL,
    group_id   uuid NOT NULL,
    PRIMARY KEY (channel_id, user_id, group_id),
    FOREIGN KEY (channel_id, user_id) REFERENCES chat.members (channel_id, user_id) ON DELETE CASCADE
);
CREATE INDEX member_groups_group ON chat.member_groups (group_id);
GRANT SELECT, INSERT, DELETE ON chat.member_groups TO aiyori_app;

-- hand_removals records that someone was taken out of a channel by hand
-- (removed or left). A group event about a membership in a group from
-- before that time brings them back no more; joining a linked group
-- again afterwards, a new link, or an add by hand does. An add by hand
-- deletes the row and the member's member_groups rows: they came by
-- hand now.
CREATE TABLE chat.hand_removals (
    channel_id uuid NOT NULL REFERENCES chat.channels (id) ON DELETE CASCADE,
    user_id    uuid NOT NULL,
    removed_at timestamptz NOT NULL,
    PRIMARY KEY (channel_id, user_id)
);
GRANT SELECT, INSERT, DELETE, UPDATE (removed_at) ON chat.hand_removals TO aiyori_app;
