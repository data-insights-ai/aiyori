-- The words of each document for chat's search
-- (docs/explanation/documents-and-polls.md, "Search"), folded by the
-- service. They stand in a table of their own, so a commit, which rewrites
-- the document's row, leaves their index alone. searched_at is the
-- updated_at they were written for: a round of the module writes them for
-- every document where the two differ, also those from before. The work
-- login reads both, as its assistants search.

-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE documents.documents ADD COLUMN searched_at timestamptz;

CREATE TABLE documents.words (
    document_id uuid PRIMARY KEY REFERENCES documents.documents (id) ON DELETE CASCADE,
    words       tsvector NOT NULL
);
CREATE INDEX words_words ON documents.words USING gin (words);

GRANT UPDATE (searched_at) ON documents.documents TO aiyori_app;
GRANT SELECT, INSERT ON documents.words TO aiyori_app;
GRANT UPDATE (words) ON documents.words TO aiyori_app;

GRANT USAGE ON SCHEMA documents TO aiyori_work;
GRANT SELECT ON documents.documents, documents.words TO aiyori_work;
