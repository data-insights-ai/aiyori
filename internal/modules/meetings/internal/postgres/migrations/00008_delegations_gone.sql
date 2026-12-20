-- contract: v0.1.32 the organization's domain-wide delegation goes (docs/explanation/connectors.md): people reach Google only through their own connections, so the service account's sealed key and what it was used for go with the table; v0.1.31 reads it for its Google settings and as the fallback of Drive and mail, which fail until it is replaced; a rollback restores the backup taken before the deploy (deploy/OPERATIONS.md)

-- +goose Up
SET LOCAL lock_timeout = '5s';
DROP TABLE meetings.delegations;
