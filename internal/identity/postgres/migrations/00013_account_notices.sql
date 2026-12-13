-- What keeps an account from being taken over without its person knowing.
--
-- email_confirmed_at: when the person redeemed an invitation whose link
-- went by mail to the account's address (invites.mailed), null when they
-- never did or an identity provider changed the address since. An admin's
-- recovery mails its link to the address, so it is refused for an
-- unconfirmed one: an admin who handed over the link, imported the
-- account or holds a provider's SCIM token could have chosen a mailbox of
-- their own. Every account before this release is unconfirmed; the
-- operator recovers it (aiyori invite).
--
-- sessions.authenticated_at: when the person proved who they are for
-- the session, a passkey's sign-in or a sign-on that asked the provider to
-- authenticate again; null for a sign-on that used the provider's own
-- session. Only a recent one counts as a recent sign-in.
--
-- No node of the release before runs beside this one: the upgrade to
-- 0.2.0 stops the api and the work role before the deploy (CHANGELOG,
-- Upgrade), so none writes an invitation, session or confirmation that
-- these columns miss.
--
-- account_notices: the mails a person must get about their account (a new
-- passkey, a new API key, a new sign-on link, a provider's change of
-- their address, to the address it replaced), written in the
-- transaction of the change and sent by the delivery module's worker,
-- which deletes each once it went or once it gave up after its attempts
-- (then audited). Rows live minutes; an erasure deletes the person's.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.users ADD COLUMN email_confirmed_at timestamptz;
GRANT UPDATE (email_confirmed_at) ON identity.users TO aiyori_app;
ALTER TABLE identity.invites ADD COLUMN mailed boolean NOT NULL DEFAULT false;
ALTER TABLE identity.sessions ADD COLUMN authenticated_at timestamptz;

CREATE TABLE identity.account_notices (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES identity.users (id),
    kind       text NOT NULL CHECK (kind IN ('passkey_added', 'api_key_created', 'sign_on_linked', 'address_changed')),
    name       text NOT NULL DEFAULT '' CHECK (length(name) <= 200),
    -- previous is the address a provider replaced, for address_changed.
    previous   text NOT NULL DEFAULT '' CHECK (length(previous) <= 320),
    attempts   integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL
);
CREATE INDEX account_notices_user ON identity.account_notices (user_id, created_at);
GRANT SELECT, INSERT, DELETE ON identity.account_notices TO aiyori_app;
GRANT UPDATE (attempts) ON identity.account_notices TO aiyori_app;
