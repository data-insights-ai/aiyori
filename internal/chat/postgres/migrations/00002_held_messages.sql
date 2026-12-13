-- Legal hold (V2-4, docs/adr/0023-legal-hold-and-ediscovery.md): a message
-- a hold covers that someone deletes disappears from the chat for everyone
-- (its row keeps deleted_at, its versions go as before), but its text and
-- files stay here for the hold. Only the holds module's export reads them,
-- through chat's records part; the retention sweep removes a row once no
-- hold covers its message any more, and its files then go to the purge.
-- New tables only; the previous release never reads or writes them, and
-- its purge would remove a held file, so a rollback ends the holds first
-- (deploy/OPERATIONS.md).

-- +goose Up
CREATE TABLE chat.held_messages (
    message_id uuid PRIMARY KEY REFERENCES chat.messages (id) ON DELETE CASCADE,
    deleted_by uuid NOT NULL,
    deleted_at timestamptz NOT NULL
);
GRANT SELECT, INSERT, DELETE ON chat.held_messages TO aiyori_app;
-- The work role's purge leaves the files of the messages kept here.
GRANT SELECT ON chat.held_messages TO aiyori_work;

CREATE TABLE chat.held_versions (
    message_id uuid NOT NULL REFERENCES chat.held_messages (message_id) ON DELETE CASCADE,
    version    integer NOT NULL CHECK (version >= 1),
    markdown   text NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (message_id, version)
);
GRANT SELECT, INSERT, DELETE ON chat.held_versions TO aiyori_app;

-- +goose StatementBegin
-- Whether the holds keep a message of channel_id by author_id written at
-- created_at. The holds come flattened, one row per channel or custodian
-- of a hold (kinds 'channel' or 'custodian', ids, and the hold's bounds):
-- a channel keeps its messages, a custodian the messages they wrote and
-- those of their direct conversations (chat.Hold.Covers holds the same
-- rule). It reads chat.channels and chat.members as its caller, who must
-- read them anyway.
CREATE FUNCTION chat.held(channel_id uuid, author_id uuid, created_at timestamptz,
    kinds text[], ids uuid[], froms timestamptz[], tos timestamptz[]) RETURNS boolean
LANGUAGE sql STABLE SET search_path = pg_catalog AS $$
    SELECT EXISTS (
        SELECT FROM unnest(kinds, ids, froms, tos) AS h(kind, id, from_at, to_at)
        WHERE created_at >= h.from_at AND created_at < h.to_at
          AND (h.kind = 'channel' AND h.id = channel_id
            OR h.kind = 'custodian' AND (h.id = author_id OR EXISTS (
                SELECT FROM chat.channels c JOIN chat.members dm ON dm.channel_id = c.id
                WHERE c.id = held.channel_id AND c.kind = 'direct' AND dm.user_id = h.id)))
    );
$$;
-- +goose StatementEnd
ALTER FUNCTION chat.held(uuid, uuid, timestamptz, text[], uuid[], timestamptz[], timestamptz[]) OWNER TO aiyori_migrate;
REVOKE ALL ON FUNCTION chat.held(uuid, uuid, timestamptz, text[], uuid[], timestamptz[], timestamptz[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION chat.held(uuid, uuid, timestamptz, text[], uuid[], timestamptz[], timestamptz[]) TO aiyori_app;
