-- The delivery module (docs/adr/0018-feature-modules.md): what reaches a
-- person outside an open tab (V2-3). A person's choice of web push and
-- the daily email digest, the browsers that receive push, and which
-- pushes went, so a mention at the level all and a job the relay hands
-- twice push once. The digest's address is kept only as a hash of the
-- address that was confirmed, so the account's address stays identity's.

-- +goose Up
CREATE SCHEMA delivery;
GRANT USAGE ON SCHEMA delivery TO aiyori_app;

-- A row exists once a person turned push or the digest on.
CREATE TABLE delivery.choices (
    user_id                 uuid PRIMARY KEY,
    push                    boolean NOT NULL DEFAULT false,
    digest_hour             smallint CHECK (digest_hour BETWEEN 0 AND 23),
    -- SHA-256 of the lowercased address that was confirmed.
    digest_address_hash     bytea,
    -- SHA-256 of the confirmation token, the address it went to and when.
    digest_token_hash       bytea,
    digest_token_address    bytea,
    digest_token_sent_at    timestamptz,
    -- The day, in the person's time zone, the last digest went.
    digest_sent_on          date,
    updated_at              timestamptz NOT NULL
);
GRANT SELECT, INSERT, DELETE, UPDATE (push, digest_hour, digest_address_hash, digest_token_hash, digest_token_address,
    digest_token_sent_at, digest_sent_on, updated_at) ON delivery.choices TO aiyori_app;

-- A browser's push subscription (RFC 8030, keys of RFC 8291). The endpoint
-- belongs to the account that registered it last.
CREATE TABLE delivery.push_subscriptions (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL,
    endpoint   text NOT NULL UNIQUE CHECK (length(endpoint) <= 2048),
    p256dh     bytea NOT NULL,
    auth       bytea NOT NULL,
    created_at timestamptz NOT NULL,
    renewed_at timestamptz NOT NULL
);
CREATE INDEX push_subscriptions_user ON delivery.push_subscriptions (user_id, renewed_at DESC);
CREATE INDEX push_subscriptions_renewed ON delivery.push_subscriptions (renewed_at);
GRANT SELECT, INSERT, DELETE, UPDATE (user_id, p256dh, auth, renewed_at) ON delivery.push_subscriptions TO aiyori_app;

-- A push that went to a person's browsers, about a message (or a
-- notification without one); kept while a push may still wait, then
-- removed by the retention sweep.
CREATE TABLE delivery.pushed (
    user_id   uuid NOT NULL,
    about     uuid NOT NULL,
    pushed_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, about)
);
CREATE INDEX pushed_at ON delivery.pushed (pushed_at);
GRANT SELECT, INSERT, DELETE ON delivery.pushed TO aiyori_app;
