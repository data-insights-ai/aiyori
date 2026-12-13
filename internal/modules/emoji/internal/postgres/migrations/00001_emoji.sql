-- The custom emoji module (V2-19, docs/adr/0018-feature-modules.md): an
-- image under a name, written ":name:" in messages and reactions. The
-- bytes are in the blob store under emoji/<id>/image (and
-- emoji/<id>/still for the first frame of an animated one), encrypted
-- like attachments. A name deleted and added again gets a new id.
-- created_by names the account that added it (no foreign key across
-- schemas); the emoji is the workspace's and stays when that account is
-- deleted. The api lists, adds, deletes and purges them; the work role
-- reads them, as assistants react with them (chat's EmojiNames port).

-- +goose Up
CREATE SCHEMA emoji;
GRANT USAGE ON SCHEMA emoji TO aiyori_app, aiyori_work;

CREATE TABLE emoji.custom_emoji (
    id           uuid PRIMARY KEY,
    name         text NOT NULL CONSTRAINT custom_emoji_name UNIQUE CHECK (name ~ '^[a-z0-9_-]{2,32}$'),
    content_type text NOT NULL CHECK (content_type IN ('image/png', 'image/gif', 'image/webp')),
    animated     boolean NOT NULL,
    created_by   uuid NOT NULL,
    created_at   timestamptz NOT NULL
);
CREATE INDEX custom_emoji_created_by ON emoji.custom_emoji (created_by);
GRANT SELECT, INSERT, DELETE ON emoji.custom_emoji TO aiyori_app;
GRANT SELECT ON emoji.custom_emoji TO aiyori_work;
