-- contract: v0.1.0 the role checks of users and invites are replaced by wider ones that admit compliance; every row an earlier release wrote passes them, and that release writes no compliance role. Compliance accounts are made members before a rollback to a release without them (deploy/OPERATIONS.md), as that release knows no such role
-- The compliance role (legal hold, docs/adr/0023-legal-hold-and-ediscovery.md):
-- a person who keeps and exports what a legal matter covers, and otherwise
-- what a member is. An admin gives it; it is never an admin's at once, so
-- whoever governs access does not also read every held conversation.

-- +goose Up
ALTER TABLE identity.users DROP CONSTRAINT users_role_check,
    ADD CONSTRAINT users_role_check CHECK (role IN ('admin', 'member', 'guest', 'compliance'));

ALTER TABLE identity.invites DROP CONSTRAINT invites_role_check,
    ADD CONSTRAINT invites_role_check CHECK (role IN ('admin', 'member', 'guest', 'compliance'));
