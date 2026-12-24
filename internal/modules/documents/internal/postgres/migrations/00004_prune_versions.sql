-- Retention removes the versions of a document its conversation no longer
-- keeps (retention.go).

-- +goose Up
SET LOCAL lock_timeout = '5s';
GRANT DELETE ON documents.versions TO aiyori_app;
