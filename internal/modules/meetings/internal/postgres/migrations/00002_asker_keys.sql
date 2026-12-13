-- The API key that chose a feed's assistant and the one that queued an
-- import by hand: the assistant's summary runs with that key and does no
-- more than it may, nothing once it is revoked (ADR 0009). NULL for a
-- browser session and for an import a meeting event queued; the release
-- before writes none, and its summaries run as the person's account, as
-- before.

-- +goose Up
ALTER TABLE meetings.feeds ADD COLUMN assistant_key_id uuid;
GRANT UPDATE (assistant_key_id) ON meetings.feeds TO aiyori_app;
ALTER TABLE meetings.imports ADD COLUMN key_id uuid;
