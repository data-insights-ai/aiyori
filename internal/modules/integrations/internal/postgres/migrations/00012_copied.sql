-- An incoming or outgoing webhook the upgrade to 0.5.0 copied into a
-- workflow (docs/adr/0037-workflows.md, "Integrations, event rules and
-- recurring tasks become workflows"): copied_at says when. The workflow
-- has the row's id and keeps the row as its own: its token, its salt
-- and its URL, so the URL, the token and the signing secret stay, and
-- rotating, pausing or deleting the workflow writes this row, where the
-- release before reads (workflows' 00026). From this release on only the
-- workflow fires a copied row; the release before reads its rows through
-- an explicit column list, ignores the column and fires its own rows
-- after a rollback.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE integrations.integrations ADD COLUMN copied_at timestamptz;
GRANT UPDATE (copied_at) ON integrations.integrations TO aiyori_app;
