-- A provider that maps a person's title manages it (provisioning), as it
-- manages the name: the person and admins change it there.

-- +goose Up
ALTER TABLE identity.managed_accounts ADD COLUMN title_managed boolean NOT NULL DEFAULT false;
