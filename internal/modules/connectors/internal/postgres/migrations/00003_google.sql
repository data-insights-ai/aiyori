-- Google as a built-in connector (docs/explanation/connectors.md, step 3): the catalog's entry
-- of the provider the meetings module compiles into Aiyori, which a
-- person connects one or more of their Google accounts to under
-- Settings → Connectors. It comes with Aiyori, so the migration adds it
-- and no admin does; an admin turns it off for the organization
-- (enabled), which offers no run its tools and lets nobody connect it.
-- Its accesses are what a person may grant at consent. A server an admin
-- added under the name google before gives the name up, as built-in
-- names come first. The release before reads no table of the schema
-- connectors.

-- +goose Up
ALTER TABLE connectors.servers ADD COLUMN enabled boolean NOT NULL DEFAULT true;
GRANT UPDATE (enabled) ON connectors.servers TO aiyori_app;

-- A built-in connector's account by the provider's stable id (OpenID
-- Connect's subject): a grant at Google is per subject and app, and is
-- revoked only when no other connection holds it.
ALTER TABLE connectors.connections ADD COLUMN subject text NOT NULL DEFAULT '' CHECK (length(subject) <= 255);
CREATE INDEX connections_subject ON connectors.connections (subject, issuer, client_id) WHERE subject <> '';
GRANT UPDATE (subject) ON connectors.connections TO aiyori_app;

UPDATE connectors.servers SET name = 'google-remote' WHERE name = 'google' AND kind <> 'builtin';
INSERT INTO connectors.servers (id, name, title, description, url, kind, auth, client_id, scopes, accesses, created_by, created_at)
VALUES ('0193f2a0-0000-7000-8000-00000000600e', 'google', 'Google', 'Your Google Calendar, Drive and Gmail.', '', 'builtin', 'oauth', '', '{}',
    '{calendar,calendarDetails,drive,personalMail,personalMailDrafts}', '00000000-0000-0000-0000-000000000000', now())
ON CONFLICT (id) DO NOTHING;
