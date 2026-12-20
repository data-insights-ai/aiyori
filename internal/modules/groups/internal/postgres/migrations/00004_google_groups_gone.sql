-- contract: v0.1.32 groups no longer follow Google Groups: Aiyori dropped the organization's domain-wide delegation that read them (docs/explanation/connectors.md), so the link, its last read and Google's watch channels go; a group that followed one keeps its members and changes by hand. v0.1.31 reads every group with these columns, so its group reads fail until it is replaced; a rollback restores the backup taken before the deploy (deploy/OPERATIONS.md)

-- +goose Up
SET LOCAL lock_timeout = '5s';
DROP TABLE groups.google_watch, groups.google_round;
ALTER TABLE groups.groups
    DROP COLUMN google_group,
    DROP COLUMN google_unmatched,
    DROP COLUMN google_synced_at,
    DROP COLUMN google_error,
    DROP COLUMN google_failed_at;
