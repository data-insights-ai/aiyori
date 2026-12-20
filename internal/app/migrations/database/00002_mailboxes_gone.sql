-- contract: v0.1.32 the team mailboxes module goes with the domain-wide delegation it read the mail through (docs/explanation/connectors.md): its schema, with every mailbox, mail thread, mail's parties and settings, and its version table go; the channels, their messages and the mailboxes' accounts stay. v0.1.31 reads the schema in its round and on its pages, which fail until it is replaced, so stop it first; a rollback restores the backup taken before the deploy (deploy/OPERATIONS.md)
-- The module's own migration set ran these objects in; with the module
-- gone, the database's set removes them. A new database never had them.

-- +goose Up
SET LOCAL lock_timeout = '5s';
DROP SCHEMA IF EXISTS mailboxes CASCADE;
DROP TABLE IF EXISTS public.mailboxes_migrations;
