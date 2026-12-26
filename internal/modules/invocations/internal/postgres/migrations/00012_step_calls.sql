-- A workflow's agent step may ask an agent that runs outside: a member's
-- call is answered by the message it posts, which its row then names.
-- Only a grant; the release before never uses it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
GRANT UPDATE (reply_id) ON invocations.invocations TO aiyori_app;
