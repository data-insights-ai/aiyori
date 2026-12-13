-- A call that waits for a person is decided by them (or ends when its
-- time is up), never removed by the work role, which writes the calls:
-- it could otherwise take the call a person was shown away and write
-- another in its place before they decide. The work role deletes only
-- what no longer waits (the prune, an erased person's decided calls).
-- SECURITY INVOKER, so current_user is the role that deletes; a trigger
-- needs no EXECUTE grant, and a foreign key's cascade runs as the owner,
-- so it is not refused. The release before deletes no pending row as the
-- work role either. The grants are unchanged: the rule is on rows.

-- +goose Up
SET LOCAL lock_timeout = '5s';
-- +goose StatementBegin
CREATE FUNCTION assistant.keep_pending_confirmations() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF OLD.state = 'pending' AND current_user = 'aiyori_work' THEN
        RAISE EXCEPTION 'a pending confirmation is decided, never deleted by the work role'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN OLD;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION assistant.keep_pending_confirmations() FROM PUBLIC;

CREATE TRIGGER confirmations_pending_stay
    BEFORE DELETE ON assistant.confirmations
    FOR EACH ROW EXECUTE FUNCTION assistant.keep_pending_confirmations();
