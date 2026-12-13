-- The api and the work role both hold the chain key and may insert, so
-- either could append an entry under any actor (ADR 0011). The database
-- records which login wrote each entry, where neither can change it:
-- written_by is set by this trigger, never by the writer, and no login
-- may update an entry. The work role serves no request, so an entry of
-- it that names a client address is refused. audit-verify fails on an
-- entry no known login wrote. Entries from before keep '' (unknown).
-- SECURITY INVOKER, so current_user is the login that inserts. The
-- release before inserts the same columns, so it runs on this schema.
-- Creating a trigger locks the table; it waits at most a few seconds.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE audit.audit_log_events ADD COLUMN written_by text NOT NULL DEFAULT '';

-- +goose StatementBegin
CREATE FUNCTION audit.record_writer() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF current_user = 'aiyori_work' AND NEW.ip_address <> '' THEN
        RAISE EXCEPTION 'the work role serves no request and records no client address'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    NEW.written_by := current_user;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION audit.record_writer() FROM PUBLIC;

CREATE TRIGGER audit_log_events_record_writer
    BEFORE INSERT ON audit.audit_log_events
    FOR EACH ROW EXECUTE FUNCTION audit.record_writer();
