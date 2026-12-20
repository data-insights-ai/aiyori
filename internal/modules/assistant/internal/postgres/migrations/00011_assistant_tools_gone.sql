-- contract: v0.1.23 an assistant no longer has groups of the modules' tools it may use: a run has the tools of what its asker connected (Google, a built-in connector, docs/explanation/connectors.md), so the api no longer writes assistants.tools; the release before, while it still runs during the deploy or after a rollback, cannot change an assistant's settings (its update is refused) until UPDATE (tools) is granted again
-- The columns assistants.tools and versions.tools stay, with their
-- defaults, for the release before to read; they go in the contract step
-- (docs/explanation/connectors.md, step 12).

-- +goose Up
REVOKE UPDATE (tools) ON assistant.assistants FROM aiyori_app;
