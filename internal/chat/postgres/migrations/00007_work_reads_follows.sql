-- An assistant run reads messages as the person who asked, and marks the
-- thread first messages that person follows (withFollowing), so the work
-- role reads which threads a person follows. Read only; grants only.

-- +goose Up
GRANT SELECT ON chat.thread_reads TO aiyori_work;
