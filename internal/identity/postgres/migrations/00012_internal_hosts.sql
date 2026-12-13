-- The hosts and ports on private networks that sign-on, the integrations
-- an admin created and a dictation server of one's own may reach
-- (docs/adr/0013-egress.md). Identity keeps them, because sign-on needs
-- them whichever modules are on; the integrations module kept them
-- before, and its entries are copied. The release before still reads and
-- writes its own table during the rollout: an entry it adds then is not
-- copied, and one it removes then stays allowed here; an admin adds or
-- removes such an entry again under Internal hosts.

-- +goose Up
CREATE TABLE identity.internal_hosts (
    host       text NOT NULL CHECK (host ~ '^[a-z0-9.:-]{1,253}$'),
    port       integer NOT NULL CHECK (port BETWEEN 1 AND 65535),
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (host, port)
);
GRANT SELECT, INSERT, DELETE ON identity.internal_hosts TO aiyori_app;

-- +goose StatementBegin
DO $$
BEGIN
    IF to_regclass('integrations.hosts') IS NULL THEN
        RETURN;
    END IF;
    INSERT INTO identity.internal_hosts (host, port, created_by, created_at)
    SELECT host, port, created_by, created_at FROM integrations.hosts
    ON CONFLICT (host, port) DO NOTHING;
END
$$;
-- +goose StatementEnd
