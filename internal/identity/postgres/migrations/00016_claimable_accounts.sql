-- claimable: a sign-on may claim the account by the verified address of
-- its person (signon claimable): an import sets it on the account it
-- creates, the account's first session clears it. Without the mark an
-- account that only lost its ways in (its passkeys when "SSO only" was
-- turned on, its links with their provider) was claimable by any
-- provider that vouches for the address, also one an admin controls; an
-- invitation recovers such an account now, under "SSO only" an admin's
-- mailed one accepted through the provider. The release before ignores
-- the column; an account it imports is recovered by an invitation. 00017
-- marks the accounts there are, apart from this one, so the table lock
-- that adding the column takes lasts milliseconds.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.users ADD COLUMN claimable boolean NOT NULL DEFAULT false;
GRANT UPDATE (claimable) ON identity.users TO aiyori_app;
