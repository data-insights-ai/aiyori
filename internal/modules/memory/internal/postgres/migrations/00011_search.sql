-- Chat's search finds the record's entries by their words
-- (docs/explanation/documents-and-polls.md, "Search"), folded as chat
-- folds a message's: the configuration is chat.search's twin and uses its
-- dictionary, so the module's index hangs on none of chat's own. The index
-- follows in a file of its own.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TEXT SEARCH CONFIGURATION memory.search (COPY = pg_catalog.simple);
ALTER TEXT SEARCH CONFIGURATION memory.search
    ALTER MAPPING FOR word, hword, hword_part WITH chat.unaccent, pg_catalog.simple;
