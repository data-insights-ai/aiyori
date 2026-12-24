-- The document a channel shows first, one at most (00007 holds it to that).
-- channel_document_until is when another took its place: from then on the
-- retention period counts for it as for any document.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE documents.documents
    ADD COLUMN channel_document boolean NOT NULL DEFAULT false,
    ADD COLUMN channel_document_until timestamptz;
GRANT UPDATE (channel_document, channel_document_until) ON documents.documents TO aiyori_app;
