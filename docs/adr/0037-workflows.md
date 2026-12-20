# 0037 Workflows

## Context

Event rules, recurring tasks, scheduled messages and integrations each
started work without a person asking, with their own store, round and
limits, and none could post on a schedule, ask for a yes, wait, branch
or reach a second channel. Templates and the upkeep of documents need
such a thing too, and must not each build one.

## Decision

- **A workflow is one trigger and a list of steps**, the second thing
  besides agents that acts without being a person (ADR 0040). Its
  definition is JSON whose kinds are data (`listWorkflowKinds`); it runs
  on River in the api, a run a row, each effect idempotent, waiting
  holding no process. There is no second job engine and no script.
- **A workflow does exactly what its owner may**, wherever they may:
  a channel's (its owners), a person's, or the workspace's (admins),
  which reaches every channel with a label its owners set. Admins
  narrow by policy; nothing needs an admin to widen. Who writes or
  enables a version owns it; it pauses when its owner loses the rights.
- **A channel's or workspace's workflow posts as an account of its
  own**, keyless and checked against its owner on every step; a
  person's posts as the person, marked as automation.
- **Automation acts where the effect is reversible, visible and
  attributed** (an entry, a document change, a message), per channel
  and per workflow `act` (default) or `propose`. Input no person wrote
  that brings a URL or mention becomes a proposal. Only what cannot be
  undone or leaves Aiyori needs a named person's approval; a writing
  `connector` or a `call` step is a standing yes given once in a
  browser session.
- **Data fills text, never targets**, and messages are read, not
  copied. Aiyori is no system of record: there is no table that
  outlives a run.
- **Integrations, event rules and recurring tasks become workflows** in
  0.5.0, copied by the upgrade with their URLs, tokens and signatures.
  **A rollback widens nothing**: the upgrade revokes their accounts'
  keys and grants in the form v0.4.9 honours, and a copied workflow
  writes its rotation, pause and deletion back to the old row.
- **A workflow is built in a builder** of its own: a graph beside the
  list on a desktop, the list alone on a phone, every drag with a way
  without dragging.
- **A template is a bundle** (an agent, channels, memberships,
  workflows, skills, documents) applied through the existing operations
  as the applier; it owns no engine and adds no permission.

How it works: [Workflows](../explanation/workflows.md) and
[Templates](../explanation/templates.md).

## Consequences

- A workflow outlives the key that enabled it; pausing or deleting it
  stops it, and the audit names the key of each version.
- A wrong entry or change is undone by a person after the fact; a
  channel that wants the click sets `propose`.
- There is no loop over a list: "for each open item" is a trigger per
  item or an outside system.

## Alternatives

- **An outside engine (Temporal, n8n)**: another service with its own
  permissions, audit and backups.
- **Workflows acting as their creator, or bound to the key that
  enabled them**: messages read as a colleague's, and every workflow
  would stop when a key expires.
- **Automation that only proposes**: people stop reading proposals;
  marked, notified and undoable is the safeguard.
- **An expression language or scripts in steps**: no form edits them,
  and data could become a target.
