-- The scanning module (docs/adr/0018-feature-modules.md): one row,
-- written once an admin first saves the settings; until then uploads are
-- not scanned. It names the ICAP service an admin runs or buys, the
-- largest file it checks and what happens to larger files and while it
-- cannot be reached. ICAP takes no key, so nothing here is secret. Only
-- the api reads and writes it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE SCHEMA scanning;
GRANT USAGE ON SCHEMA scanning TO aiyori_app;

CREATE TABLE scanning.settings (
    id            boolean PRIMARY KEY DEFAULT true CHECK (id),
    mode          text NOT NULL CHECK (mode IN ('off', 'icap')),
    url           text NOT NULL CHECK (char_length(url) <= 500),
    max_size      bigint NOT NULL CHECK (max_size BETWEEN 1048576 AND 1073741824),
    over_limit    text NOT NULL CHECK (over_limit IN ('store', 'refuse')),
    unreachable   text NOT NULL CHECK (unreachable IN ('hold', 'release')),
    release_after integer NOT NULL CHECK (release_after BETWEEN 300 AND 604800),
    backfill_per_minute integer NOT NULL DEFAULT 60 CHECK (backfill_per_minute BETWEEN 1 AND 600),
    updated_by    uuid NOT NULL,
    updated_at    timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (mode, url, max_size, over_limit, unreachable, release_after, backfill_per_minute, updated_by, updated_at)
    ON scanning.settings TO aiyori_app;
