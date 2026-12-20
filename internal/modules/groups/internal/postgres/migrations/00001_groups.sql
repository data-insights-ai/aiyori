-- The user groups module (docs/explanation/user-groups.md, docs/adr/0018-feature-modules.md): a
-- unique lower-case handle such as "backend", a display name, and people
-- as members. The workspace rule identity.workspace.group_creation says
-- who creates them; their creator and admins change them. An identity
-- provider may manage a group over SCIM (docs/explanation/provisioning.md): its sign-on
-- provider and its id for the group (externalId); only that provider's
-- provisioning changes it, and a removed provider leaves it as an
-- ordinary group.

-- +goose Up
CREATE SCHEMA groups;
GRANT USAGE ON SCHEMA groups TO aiyori_app;

CREATE TABLE groups.groups (
    id           uuid PRIMARY KEY,
    handle       text NOT NULL UNIQUE
                 CHECK (handle ~ '^[a-z0-9][a-z0-9._-]{0,39}$' AND handle NOT IN ('channel', 'here', 'everyone')),
    display_name text NOT NULL CHECK (length(display_name) BETWEEN 1 AND 100),
    created_by   uuid NOT NULL REFERENCES identity.users (id),
    created_at   timestamptz NOT NULL,
    updated_at   timestamptz NOT NULL,
    managed_by   uuid REFERENCES identity.sign_on_providers (id) ON DELETE SET NULL,
    external_id  text CHECK (length(external_id) BETWEEN 1 AND 255),
    CONSTRAINT groups_external UNIQUE (managed_by, external_id)
);
CREATE INDEX groups_created_by ON groups.groups (created_by);
GRANT SELECT, INSERT, DELETE ON groups.groups TO aiyori_app;
GRANT UPDATE (handle, display_name, updated_at, external_id) ON groups.groups TO aiyori_app;

CREATE TABLE groups.members (
    group_id uuid NOT NULL REFERENCES groups.groups (id) ON DELETE CASCADE,
    user_id  uuid NOT NULL REFERENCES identity.users (id),
    added_at timestamptz NOT NULL,
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX members_user ON groups.members (user_id);
GRANT SELECT, INSERT, DELETE ON groups.members TO aiyori_app;
