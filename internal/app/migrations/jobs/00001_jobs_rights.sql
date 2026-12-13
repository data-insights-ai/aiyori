-- River's own migrations create its tables in the schema jobs
-- (migrations.Sets). The api enqueues jobs in the transactions of the
-- changes that cause them and works them, and so does the work role
-- (ADR 0007): River's client inserts, claims, completes and cleans up
-- jobs, elects a leader and registers its queues; on PostgreSQL it
-- notifies with NOTIFY, so river_notification (its outbox for other
-- databases) stays unused. REINDEX stays with the owner (rho-kit's
-- periodic turns River's reindexer off).

-- +goose Up
GRANT USAGE ON SCHEMA jobs TO aiyori_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON jobs.river_job, jobs.river_leader, jobs.river_queue TO aiyori_app;
GRANT SELECT ON jobs.river_migration TO aiyori_app;
GRANT USAGE ON SEQUENCE jobs.river_job_id_seq TO aiyori_app;

GRANT USAGE ON SCHEMA jobs TO aiyori_work;
GRANT SELECT, INSERT, UPDATE, DELETE ON jobs.river_job, jobs.river_leader, jobs.river_queue TO aiyori_work;
GRANT SELECT ON jobs.river_migration TO aiyori_work;
GRANT USAGE ON SEQUENCE jobs.river_job_id_seq TO aiyori_work;
