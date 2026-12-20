-- The step kinds say what a step does (docs/adr/0037-workflows.md,
-- "Steps"): assistant is agent, entry is record, and the agent step names
-- its agent in agentId. Only release candidates of 0.5.0 wrote workflows;
-- their definitions, steps of runs and the policy's allowed kinds take
-- the new names. An escaped quote is a text value's, not a kind or a
-- field, so the replacement skips it.

-- +goose Up
SET LOCAL lock_timeout = '5s';

UPDATE workflows.versions
SET definition = regexp_replace(regexp_replace(regexp_replace(definition::text,
        '(?<!\\)"kind": "assistant"', '"kind": "agent"', 'g'),
        '(?<!\\)"kind": "entry"', '"kind": "record"', 'g'),
        '(?<!\\)"assistantId": ', '"agentId": ', 'g')::jsonb
WHERE definition::text ~ '"kind": "(assistant|entry)"';

UPDATE workflows.run_steps SET kind = 'agent' WHERE kind = 'assistant';
UPDATE workflows.run_steps SET kind = 'record' WHERE kind = 'entry';

UPDATE workflows.policy
SET step_kinds = array_replace(array_replace(step_kinds, 'assistant', 'agent'), 'entry', 'record')
WHERE step_kinds && ARRAY['assistant', 'entry'];
