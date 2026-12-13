-- The database's own setup. The public schema is not a place for
-- application tables: every module owns a schema of its own, and no login
-- gets rights by default. The schemas of rho-kit's transactional outbox
-- (outbox_entries; the relay publishes realtime events from it) and audit
-- log (audit_log_events, ADR 0011) are created here; its migrations
-- create the tables in them (MigrationsInSchema) and its stores name them
-- (WithSchema). Their grants follow rho-kit's migrations, in
-- internal/app/migrations/outbox and audit. pg_trgm, which rho-kit's
-- audit search index needs, goes into a schema of its own that no login
-- uses.

-- +goose Up
REVOKE ALL ON SCHEMA public FROM PUBLIC;

CREATE SCHEMA outbox;
GRANT USAGE ON SCHEMA outbox TO aiyori_app;

CREATE SCHEMA audit;
GRANT USAGE ON SCHEMA audit TO aiyori_app;
CREATE SCHEMA extensions;
CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA extensions;
