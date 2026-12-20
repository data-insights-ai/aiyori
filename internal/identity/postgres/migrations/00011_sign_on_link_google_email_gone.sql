-- contract: v0.1.32 a sign-on link no longer keeps the address Google vouched for: only the organization's domain-wide delegation acted as it and Google Groups matched people by it, and both are gone (docs/explanation/connectors.md), so the personal data goes with the column and its index; v0.1.31 writes it at every sign-in and reads it with every link, so its sign-ins fail until it is replaced; a rollback restores the backup taken before the deploy (deploy/OPERATIONS.md)

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.sign_on_links DROP COLUMN google_email;
