-- contract: v0.1.34 the move of the people's Google connections to the connectors module is finished (docs/explanation/connectors.md) and v0.1.34 has no code for meetings.connections; the rows the move could not take go with the table. v0.1.33 still uses it: its worker's move job fails and logs every round, a person's export fails, and an account deletion stops at the meetings part, so chat, notify and the data stage stay undone. compliance recorded the erasure first, and v0.1.34's retention sweep (RETENTION_INTERVAL) finishes it. During a rolling deploy that is minutes; after a rollback it lasts until v0.1.34 is back, or the backup taken before the deploy is restored (deploy/OPERATIONS.md)
-- No foreign key, view or function refers to the table since 00007; its
-- grants and indexes go with it. meetings.apps keeps Google's columns,
-- which the one-time move of Google's app (google-app-move) reads.

-- +goose Up
SET LOCAL lock_timeout = '5s';
DROP TABLE meetings.connections;
