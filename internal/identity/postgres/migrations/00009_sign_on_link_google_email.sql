-- A link through a Google provider keeps the address Google vouched for:
-- a Workspace account's (hd) verified address, set at each sign-in, NULL
-- otherwise. The organization's Google Workspace connection acts only as
-- that address, and Google Groups match people by it, never by the
-- profile address an invitation took (V2-6 review).

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.sign_on_links ADD COLUMN google_email text CHECK (length(google_email) BETWEEN 3 AND 254);
CREATE INDEX sign_on_links_google_email ON identity.sign_on_links (lower(google_email)) WHERE google_email IS NOT NULL;
GRANT UPDATE (google_email) ON identity.sign_on_links TO aiyori_app;
