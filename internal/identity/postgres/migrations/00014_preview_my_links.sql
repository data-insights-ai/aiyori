-- Whether the links a person posts get previews (the previews module asks
-- it for a message's author), beside link_previews, which only shows or
-- hides previews for them. A row the release before writes takes the
-- default, on; that release reads nothing of the column.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.preferences ADD COLUMN preview_my_links boolean NOT NULL DEFAULT true;
