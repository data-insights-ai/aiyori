-- Groups from the sign-on group claim (docs/explanation/user-groups.md): for a provider
-- without SCIM, an admin marks a group as managed by that provider's
-- claim (the OIDC groups claim, the SAML groups attribute) with the value
-- that names it there; each sign-in through the provider then sets the
-- person's membership. A group is managed by SCIM (managed_by) or by a
-- claim, never both. A removed provider leaves the group as an ordinary
-- one.

-- +goose Up
ALTER TABLE groups.groups
    ADD COLUMN claim_provider uuid REFERENCES identity.sign_on_providers (id) ON DELETE SET NULL,
    ADD COLUMN claim text CHECK (length(claim) BETWEEN 1 AND 255),
    ADD CONSTRAINT groups_one_manager CHECK (managed_by IS NULL OR claim_provider IS NULL),
    ADD CONSTRAINT groups_claim UNIQUE (claim_provider, claim);
CREATE INDEX groups_claim_provider ON groups.groups (claim_provider);
GRANT UPDATE (claim_provider, claim) ON groups.groups TO aiyori_app;
