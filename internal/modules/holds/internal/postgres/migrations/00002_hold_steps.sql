-- The steps of a hold and of the holds' settings with the reason the
-- compliance account gave for each (docs/explanation/legal-holds.md). The reason is free text
-- about a matter, so it stays in this schema, which only compliance
-- accounts read through the API; the audit log names the step by its id.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE holds.steps (
    id        uuid PRIMARY KEY,
    -- The hold; NULL for a change of the settings.
    hold_id   uuid REFERENCES holds.holds (id) ON DELETE CASCADE,
    action    text NOT NULL CHECK (action IN ('created', 'updated', 'released', 'exportRequested', 'exportDownloaded', 'settingsUpdated')),
    -- The compliance account that took it; NULL once erased.
    actor_id  uuid,
    reason    text NOT NULL CHECK (length(reason) BETWEEN 1 AND 1000),
    export_id uuid,
    at        timestamptz NOT NULL,
    CHECK ((action = 'settingsUpdated') = (hold_id IS NULL)),
    CHECK ((action IN ('exportRequested', 'exportDownloaded')) = (export_id IS NOT NULL))
);
CREATE INDEX steps_hold ON holds.steps (hold_id, id DESC);
CREATE INDEX steps_actor ON holds.steps (actor_id) WHERE actor_id IS NOT NULL;
GRANT SELECT, INSERT ON holds.steps TO aiyori_app;
GRANT UPDATE (actor_id) ON holds.steps TO aiyori_app;
