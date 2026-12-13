-- widens: account_notices_kind_check admits sign_on_refused, the mail every admin gets when a provider vouched for an address an account holds and the sign-on was refused; every row an earlier release wrote passes it, and after a rollback the release before, which has no text for such a notice, mails one still pending without subject or text, which only an admin gets
--
-- For sign_on_refused, previous holds the address the provider vouched
-- for, and name the provider. The check is validated by 00019, so this
-- migration holds its lock only for the swap.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.account_notices DROP CONSTRAINT account_notices_kind_check;
ALTER TABLE identity.account_notices ADD CONSTRAINT account_notices_kind_check
    CHECK (kind IN ('passkey_added', 'api_key_created', 'sign_on_linked', 'address_changed', 'sign_on_refused')) NOT VALID;
