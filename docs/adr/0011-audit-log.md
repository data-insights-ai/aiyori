# 0011 Audit log

## Context

Admins and auditors must see who did what, and someone with the
database must not rewrite it unnoticed.

## Decision

- Security-relevant actions, declared per module in its fragment, go to
  an append-only log in the schema `audit` (rho-kit
  `observability/auditlog`), by identifiers only: never content, names,
  tokens or text a model wrote.
- **An HMAC chain** keyed with `AUDIT_CHAIN_KEY` outside the database;
  `aiyori audit-verify` checks it against a head the operator keeps.
- **Written with the change**: a success in the change's transaction,
  a refusal after it.
- **Only the api holds the chain key and inserts.** The work role hands
  its entries over through an outbox of its own; the api checks whom it
  says it acted for and seals them at its own time.
- The api never deletes: old entries go by cuts it signs and a login of
  their own applies (ADR 0016).

How it works: [Audit log](../explanation/audit-log.md).

## Consequences

- The newest entries are proven only while the operator keeps the anchor
  and runs `audit-verify`.
- A compromised work role can state what an assistant did in its runs,
  marked as handed over, but writes nothing in a person's name.

## Alternatives

- **Appending after the commit only**: a crash loses a change's entry.
- **Grants only, or a hash without a key**: a database administrator
  rewrites history unnoticed.
- **An external log or WORM storage**: one more service to run.
