-- The operations of ADR 0040: the workspace's switch and a conversation's
-- switch turn on and off, a channel's owners set and remove an agent's
-- grant, members give and withdraw their yes, a person is shown an
-- agent's host again when it changes, and an owner opts in to the
-- envelope and out. Only grants: the release before runs on them
-- unchanged.

-- +goose Up
SET LOCAL lock_timeout = '5s';
GRANT INSERT, UPDATE (mention_without_membership, updated_at) ON invocations.settings TO aiyori_app;
GRANT DELETE ON invocations.switches TO aiyori_app;
GRANT UPDATE (grant_reach, grant_documents, set_at), DELETE ON invocations.policies TO aiyori_app;
GRANT UPDATE (host, shown_at) ON invocations.notices TO aiyori_app;
GRANT UPDATE (version, opted_in_at), DELETE ON invocations.envelopes TO aiyori_app;
