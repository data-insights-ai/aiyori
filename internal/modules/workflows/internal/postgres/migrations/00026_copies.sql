-- The workflows the upgrade to 0.5.0 copied from incoming and outgoing
-- webhooks, event rules and recurring tasks have their source row's id
-- (docs/adr/0037-workflows.md, "Rollback widens nothing"). Disabling such
-- a workflow (a person, or the engine's pause) pauses its source row,
-- and deleting it deletes the row, in the same transaction: the release
-- before, which ignores the copies and fires its own rows after a
-- rollback, then fires nothing the workflow no longer does. A recurring
-- task has no pause, so disabling its workflow deletes it. Enabling the
-- workflow again leaves the source as it is: after a rollback it does
-- less, never more. Rotating the workflow's token or signing secret
-- writes the integration's row itself, which the workflow keeps as its
-- own (integrations' 00012).
--
-- A workflow has its source's id only as its copy, so the trigger finds
-- the source by the id alone: also one whose copy stopped before it marked
-- it copied, which then is never copied again.
--
-- The trigger acts with the rights of the login that changes the
-- workflow, the api's, which holds them on those tables; the function
-- names every table with its schema, and only the trigger calls it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
-- +goose StatementBegin
CREATE FUNCTION workflows.retire_copied_source() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF TG_OP = 'DELETE' OR NEW.deleted_at IS NOT NULL THEN
        DELETE FROM integrations.integrations WHERE id = OLD.id;
        DELETE FROM assistant.event_rules WHERE id = OLD.id;
        DELETE FROM assistant.tasks WHERE id = OLD.id;
    ELSIF OLD.enabled AND NOT NEW.enabled THEN
        UPDATE integrations.integrations SET paused_at = now()
        WHERE id = OLD.id AND paused_at IS NULL;
        UPDATE assistant.event_rules SET paused = true, updated_at = now()
        WHERE id = OLD.id AND NOT paused;
        DELETE FROM assistant.tasks WHERE id = OLD.id;
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION workflows.retire_copied_source() FROM PUBLIC;
CREATE TRIGGER retire_copied_source AFTER UPDATE OF enabled, deleted_at OR DELETE ON workflows.workflows
    FOR EACH ROW EXECUTE FUNCTION workflows.retire_copied_source();
