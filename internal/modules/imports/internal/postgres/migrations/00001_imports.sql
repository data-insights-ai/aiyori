-- The imports module (V2-18): imports from Mattermost, the lines each
-- skipped and the key in the source of every object imported, by which a
-- run again finds what it made. Counts and line numbers, never content.

-- +goose Up
CREATE SCHEMA imports;
GRANT USAGE ON SCHEMA imports TO aiyori_app;

CREATE TABLE imports.runs (
    id             uuid PRIMARY KEY,
    state          text NOT NULL CHECK (state IN ('uploading', 'analyzing', 'ready', 'importing', 'done', 'failed')),
    failure        text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL,
    -- The admin who started it last, or uploaded it; NULL once erased.
    created_by     uuid,
    finished_at    timestamptz,
    archive_size   bigint NOT NULL CHECK (archive_size >= 0),
    -- How many blobs (imports/<id>/<n>) hold the archive; 0 once deleted.
    chunks         integer NOT NULL CHECK (chunks >= 0),
    -- How much of the JSONL file is copied out, inflated, into blobs
    -- (imports/<id>/jsonl/<n>), whether all of it, and the byte its pass
    -- goes on from.
    jsonl_size     bigint NOT NULL DEFAULT 0 CHECK (jsonl_size >= 0),
    jsonl_copied   boolean NOT NULL DEFAULT false,
    line_offset    bigint NOT NULL DEFAULT 0 CHECK (line_offset >= 0),
    teams          jsonb NOT NULL DEFAULT '[]',
    bots           jsonb NOT NULL DEFAULT '[]',
    team           text NOT NULL DEFAULT '',
    confirmed_bots text[] NOT NULL DEFAULT '{}',
    -- The names of the archive's custom emoji, which its reactions use.
    emoji          text[] NOT NULL DEFAULT '{}',
    lines_done     integer NOT NULL DEFAULT 0,
    lines_total    integer NOT NULL DEFAULT 0,
    counts         jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX runs_archives ON imports.runs (updated_at) WHERE chunks > 0 OR state = 'uploading';
-- One import holds an archive at a time, so unfinished ones cannot fill
-- the blob store.
CREATE UNIQUE INDEX runs_one_archive ON imports.runs ((true)) WHERE chunks > 0 OR state = 'uploading';
GRANT SELECT, INSERT, DELETE ON imports.runs TO aiyori_app;
GRANT UPDATE (state, failure, updated_at, created_by, finished_at, archive_size, chunks, jsonl_size, jsonl_copied, line_offset,
    teams, bots, team, confirmed_bots, emoji, lines_done, lines_total, counts) ON imports.runs TO aiyori_app;

CREATE TABLE imports.problems (
    run_id uuid NOT NULL REFERENCES imports.runs (id) ON DELETE CASCADE,
    line   integer NOT NULL,
    reason text NOT NULL,
    PRIMARY KEY (run_id, line, reason)
);
GRANT SELECT, INSERT ON imports.problems TO aiyori_app;

-- An imported object: its kind and key in the source (a username, a
-- channel name, a conversation's members) under its team's namespace,
-- and its id here. Kept when its run is deleted.
CREATE TABLE imports.objects (
    namespace  text NOT NULL,
    kind       text NOT NULL,
    source_key text NOT NULL,
    target_id  uuid NOT NULL,
    run_id     uuid NOT NULL,
    PRIMARY KEY (namespace, kind, source_key)
);
CREATE INDEX objects_target ON imports.objects (target_id);
GRANT SELECT, INSERT, DELETE ON imports.objects TO aiyori_app;

-- The people of a run's archive and where each goes (IMP-1): an account
-- here, a new account or a removed one (skip). Analysis writes each with
-- a suggestion (an account only by a unique address that is no admin's;
-- a name is a hint), an admin changes it before the run starts, and the run
-- deletes them once it is done; the objects keep what it chose.
CREATE TABLE imports.people (
    run_id       uuid NOT NULL REFERENCES imports.runs (id) ON DELETE CASCADE,
    username     text NOT NULL,
    email        text NOT NULL DEFAULT '',
    display_name text NOT NULL DEFAULT '',
    teams        text[] NOT NULL DEFAULT '{}',
    deactivated  boolean NOT NULL DEFAULT false,
    action       text NOT NULL CHECK (action IN ('account', 'new', 'skip')),
    account_id   uuid CHECK ((action = 'account') = (account_id IS NOT NULL)),
    -- An account the person may be, which no admin chose yet: by name, or
    -- an admin's by address. Never preselected; an admin picks it.
    match_account_id uuid,
    match_by     text CHECK ((match_by IS NULL) = (match_account_id IS NULL) AND match_by IN ('name', 'address')),
    -- Whether the action is the analysis's suggestion, no admin's choice.
    suggested    boolean NOT NULL DEFAULT true,
    -- Whether an earlier run imported the person, whose target stays.
    kept         boolean NOT NULL DEFAULT false,
    PRIMARY KEY (run_id, username)
);
CREATE INDEX people_account ON imports.people (account_id) WHERE account_id IS NOT NULL;
GRANT SELECT, INSERT, DELETE ON imports.people TO aiyori_app;
GRANT UPDATE (action, account_id, match_account_id, match_by, suggested, kept) ON imports.people TO aiyori_app;
