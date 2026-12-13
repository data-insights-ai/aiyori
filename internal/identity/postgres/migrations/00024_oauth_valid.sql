-- The constraints 00023 added hold for every row.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.api_keys VALIDATE CONSTRAINT api_keys_client_fkey;
ALTER TABLE identity.workspace VALIDATE CONSTRAINT workspace_mcp_oauth_check;
ALTER TABLE identity.account_notices VALIDATE CONSTRAINT account_notices_kind_check;
