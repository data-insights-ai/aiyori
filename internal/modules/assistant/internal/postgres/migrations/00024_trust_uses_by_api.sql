-- contract: v0.3.0 the work role no longer writes the trust rules' counts; a rollback's work role cannot count a call a rule lets run, so every such call asks the person until it runs again on this release
-- Only the api writes trust_uses (docs/explanation/trust-rules.md): it counts a module tool's
-- call as it runs it, and the work role's own tools when the work role
-- asks it to. A work role that is taken over can then neither wipe a
-- rule's count nor run past its hourly caps in the person's accounts;
-- it reads the count to ask the person before the api would refuse.

-- +goose Up
SET LOCAL lock_timeout = '5s';
REVOKE INSERT, DELETE ON assistant.trust_uses FROM aiyori_work;
GRANT SELECT, INSERT, DELETE ON assistant.trust_uses TO aiyori_app;
