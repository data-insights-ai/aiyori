-- Runs when the data directory is created (and for every test database,
-- internal/app/testdb); an existing host runs it again before a release
-- that adds a login (deploy/OPERATIONS.md, "Deploy a release"), so every
-- step is idempotent. The migrate login owns the database and every schema
-- in it; the api's login (aiyori_app), the work role's (aiyori_work)
-- and audit-prune's (aiyori_audit_retention, ADR 0016) may only connect
-- and get each right from the migration that creates the object. The
-- exporter's login (aiyori_monitor) reads the server's statistics through
-- pg_monitor and no table.
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'aiyori_migrate') THEN
        CREATE ROLE aiyori_migrate LOGIN;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'aiyori_app') THEN
        CREATE ROLE aiyori_app LOGIN;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'aiyori_work') THEN
        CREATE ROLE aiyori_work LOGIN;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'aiyori_audit_retention') THEN
        CREATE ROLE aiyori_audit_retention LOGIN;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'aiyori_monitor') THEN
        CREATE ROLE aiyori_monitor LOGIN;
    END IF;
    EXECUTE format('ALTER DATABASE %I OWNER TO aiyori_migrate', current_database());
    EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO aiyori_app', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO aiyori_work', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO aiyori_audit_retention', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO aiyori_monitor', current_database());
END
$$;

-- No statement or transaction of the api or the work role holds a
-- connection without end:
-- - Statements: the api's run within the request's 30 seconds
--   (internal/app/limits), so a minute is generous; the work role's and
--   the pruner's delete and import in bulk, so a quarter of an hour. A
--   transaction may lower it (search, 5 seconds).
-- - Transactions: an open one holds back what every reader of the cluster
--   may clean up and the cursor of syncChanges (ADR 0032). None waits on
--   the network inside a transaction; the longest of the api are the
--   retention sweep's, which deletes 200 threads in one, and an erasure's
--   steps, which run on this login too, so five minutes; the work role's
--   never span a job, so 20 minutes, above its statements' 15; the
--   pruner cuts the audit chain in one, so 30. Idle inside a transaction
--   is milliseconds between statements, at most a wait for a second
--   connection, so 30 seconds.
-- An operator's command on the api's login (audit-verify reads the whole
-- chain in one statement) lifts the statement and transaction timeouts to
-- an hour on its own connections (internal/app/command.go). The migrate
-- login keeps none: a migration may run long and sets its own
-- lock_timeout.
ALTER ROLE aiyori_app SET statement_timeout = '60s';
ALTER ROLE aiyori_work SET statement_timeout = '15min';
ALTER ROLE aiyori_audit_retention SET statement_timeout = '15min';
ALTER ROLE aiyori_app SET transaction_timeout = '5min';
ALTER ROLE aiyori_work SET transaction_timeout = '20min';
ALTER ROLE aiyori_audit_retention SET transaction_timeout = '30min';
ALTER ROLE aiyori_app SET idle_in_transaction_session_timeout = '30s';
ALTER ROLE aiyori_work SET idle_in_transaction_session_timeout = '30s';
ALTER ROLE aiyori_audit_retention SET idle_in_transaction_session_timeout = '30s';
-- The exporter's queries read statistics in milliseconds; a scrape that
-- takes longer is dropped by Prometheus after ten seconds anyway.
ALTER ROLE aiyori_monitor SET statement_timeout = '10s';
GRANT pg_monitor TO aiyori_monitor;

-- pgvector (the aiyori-postgres image, deploy/postgres) for the vectors of
-- the workspace search (chat.message_embeddings). It is not a trusted
-- extension, so the superuser creates it here, in a schema of its own
-- that the migrate login cannot change. The migrate login owns the
-- vectors and the function that stores them (the work role calls it), the
-- app login searches them.
CREATE SCHEMA IF NOT EXISTS pgvector;
CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA pgvector;
REVOKE ALL ON SCHEMA pgvector FROM PUBLIC;
GRANT USAGE ON SCHEMA pgvector TO aiyori_migrate, aiyori_app;
