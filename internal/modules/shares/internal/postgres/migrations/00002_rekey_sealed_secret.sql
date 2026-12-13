-- A rotation of SECRETS_KEK re-wraps the connecting side's sealed signing
-- secret (`aiyori rekey`, deploy/OPERATIONS.md), which the api's login
-- otherwise only inserts. The release before needs nothing of it.

-- +goose Up
GRANT UPDATE (sealed_secret) ON shares.shares TO aiyori_app;
