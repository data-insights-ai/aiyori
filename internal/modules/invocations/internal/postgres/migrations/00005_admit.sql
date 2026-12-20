-- An agent that is no member is admitted on its members' yeses and, for
-- an external one, its owner's envelope opt-in, also for a wake in the
-- work role; a hosted run's cost is added to its invocation there (docs/explanation/agents.md, "The invocation log"). Only grants: the release before runs on
-- them unchanged.

-- +goose Up
SET LOCAL lock_timeout = '5s';
GRANT SELECT ON invocations.consents, invocations.envelopes TO aiyori_work;
GRANT UPDATE (cost_usd) ON invocations.invocations TO aiyori_work;
