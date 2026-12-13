-- contract: v0.2.0 the hosts on private networks are identity's (identity.internal_hosts), and neither v0.1.35 nor v0.2.0 reads or writes integrations.hosts, so it goes; a rollback to v0.1.35 runs on this schema as before
-- Its grants go with it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
DROP TABLE integrations.hosts;
