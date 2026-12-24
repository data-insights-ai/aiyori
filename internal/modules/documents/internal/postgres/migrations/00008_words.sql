-- What chat's search finds a document by
-- (docs/explanation/documents-and-polls.md, "Search"): its words, and its
-- pieces, the title and the blocks of text, by place, as text and folded,
-- so a search parses no document. It stands in a table of its own, so a
-- commit, which rewrites the document's row, leaves the index alone.
-- searched_at is the updated_at it was written for: a round of the module
-- writes it for every document where the two differ, also those from before,
-- and the search shows a document by it only while the two are equal and
-- version is the document's. search_failed_at is when writing it failed
-- last. The work login reads both, as its assistants search.

-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE documents.documents ADD COLUMN searched_at timestamptz, ADD COLUMN search_failed_at timestamptz;

CREATE TABLE documents.words (
    document_id uuid PRIMARY KEY REFERENCES documents.documents (id) ON DELETE CASCADE,
    version     integer NOT NULL,
    words       tsvector NOT NULL,
    places      integer[] NOT NULL,
    texts       text[] NOT NULL,
    folded      text[] NOT NULL
);
CREATE INDEX words_words ON documents.words USING gin (words);

GRANT UPDATE (searched_at, search_failed_at) ON documents.documents TO aiyori_app;
GRANT SELECT, INSERT ON documents.words TO aiyori_app;
GRANT UPDATE (version, words, places, texts, folded) ON documents.words TO aiyori_app;

GRANT USAGE ON SCHEMA documents TO aiyori_work;
GRANT SELECT ON documents.documents, documents.words TO aiyori_work;
