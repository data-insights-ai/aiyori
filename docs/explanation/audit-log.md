# Audit log

The decision is [ADR 0011](../adr/0011-audit-log.md); this page holds how it works and why.

## Overview

- **What.** Security-relevant actions (sign-ins and failures, sessions,
  invitations, keys, service accounts, accounts, assistants, channels
  and members, deleted messages and files, integrations), declared per
  module in its fragment (ADR 0018). An entry names actor, key, action,
  target, outcome, time, request id and client address; never content,
  channel names, tokens or secrets, nor text a model wrote (a judge's
  reason, a file name it chose: a keyed hash of it at most).
- **Where.** rho-kit's `observability/auditlog` in the schema `audit`.
  `internal/audit` sits below every module. The app login may only
  insert and read.
- **Chain.** Each entry carries an HMAC over its fields and the previous
  HMAC, keyed with `AUDIT_CHAIN_KEY` outside the database.
  `aiyori audit-verify` checks the chain and prints its head, which the
  operator keeps off the host as the next run's anchor. Older keys stay
  in `AUDIT_CHAIN_KEYS_OLDER`; a new key writes a rotation marker. Page
  cursors are signed.
- **Written with the change.** A success is appended as the change's
  transaction's last statement, or handed over in it (work role), so
  both commit or neither does. A refusal or failure is appended or
  handed over after the transaction, so a rollback keeps it; if that
  fails the entry is logged, counted
  (`AuditEntryDropped`) and the request still succeeds.
- **Reading.** Admins filter and export CSV or JSON; a key needs
  `audit:admin-read` (ADR 0009). CSV formula cells are escaped; a
  cut-short export lacks its trailer row or closing bracket.
- **Who writes it.** Only the api holds the chain key and inserts. The
  work role, the most exposed process (it talks to the model providers
  and the sandboxes), holds no audit key and no right on the schema: it
  hands each entry to the api through an outbox of its own
  (`audit_handover`, apart from that of live events and notifications),
  in the change's transaction for a success and after it for a refusal
  or failure, as the api writes its own. Only the actions its jobs
  record are handed over and accepted (`auditing.WorkActions`, which a
  test holds to the call graph of the work role's code), none that changes a membership, a
  role or a hold. The api's audit relay chains each
  (`auditing.Receiver`) under its outbox entry's id, marked
  `handedBy: work` and sealed at the api's time, the time the
  work role states kept only as `handedAt`, so it cannot backdate an act
  before a hold, a deletion or a cut. It names no API key or request:
  the work role serves none. The work role acts as assistants and runs
  what people asked for, never as a person, and whom it says it acted
  for is checked. An entry of an assistant's run names the run (`run`);
  the api sets `requestedBy` itself to the asker of the run's tool grant
  (`audit.Runs`), the record the api writes as it queues a person's
  answer and the work login cannot write, not of the runs table, which
  the work role writes. It keeps the actor and the asker only if the
  entry is that run's: its assistant, its conversation, a target of the
  run (its reply, its assistant) where the action has one, and no later
  than the grant ends plus `AUDIT_HANDOVER_GRACE` (the audit relay's
  retries); otherwise it names neither. A run without a grant (an
  observer's, an event rule's, one an assistant's mention started) names
  nobody who asked and keeps the run it stated only as `runUnverified`,
  with an assistant as its actor the api could not check. A woken run (a
  follow-up's or a task's) names nobody who asked either, unless the
  person set its task through the API: the work role writes the other
  tasks, so their asker is its word. Such an entry names the run that
  set the task (`woken`), for an admin to follow the chain by hand. Any
  other entry (a connector's long job, a skills import and the skills
  it creates or replaces) keeps an
  assistant as its actor and names no person: who started a skills
  import is in the api's own entry of the same target. Imports, hold
  exports and the direct conversation a task opens are the api's own
  entries. An entry that stated otherwise is chained as the records have
  it and counted. A trigger records the inserting login in
  `written_by`, which no login sets or changes; `audit-verify` fails on
  an entry of a login other than the api, or of the work role after the
  last entry it wrote itself (`audit.work_wrote_until`, which only the
  migration that took its rights writes). Holds take no membership change from a handed-over
  entry, and a person's data export lists the runs they asked an
  assistant for by that `requestedBy`.
- **Retention.** `AUDIT_RETENTION_DAYS` (365, at least 90). The api never
  deletes; old entries go by signed cuts applied only by the login
  `aiyori_audit_retention` (ADR 0016), which keeps each cut it applies
  in `audit_log_cuts` in the same transaction. `audit-verify` fails
  when the retention record's watermark is no kept cut's that the api
  signed, or when that cut kept less than the minimum retention.

## Consequences

- The newest entries are proven only while the operator keeps the anchor
  and runs `audit-verify`.
- Only an entry appended or handed over after the transaction can be
  lost, and the alert shows it. A handed-over entry is chained once the
  relay reaches it, and once only: tried again, its id is in the log. One
  the api refuses (an action not the work role's, an entry rho-kit
  rejects) or cannot chain after ten tries is dropped and counted, so
  the same alert shows it.
- A lost chain key leaves its entries unverifiable. Each Compose backup
  carries the keys, encrypted to the backup key with the database
  (ADR 0036); a cluster keeps them in its secret store.
- A compromised work role cannot write an entry in a person's name or
  seal one. It can still state, in an entry handed over, that an
  assistant acted in one of its runs, and the details of what it did;
  such an entry says it was handed over, and who asked is the api's
  grant of a run a person asked for through the api, which ties them
  only to that run's entries while it could act. The price: entries of
  woken runs, of runs without a grant and of long jobs name nobody, so a
  person's data export misses them and an admin finds who asked through
  `woken` and the task, by hand. The paths a model chose are hashed with
  `AUDIT_TARGET_KEY`, which both roles hold, not with the chain key.
- The minimum retention holds against the login that deletes, not
  against the api together with it: the api signs the cuts. A record
  from before cuts were kept passes while it names the watermark the
  migration copied to `audit_log_uncut`, which only the migration
  writes; any later removal needs a kept cut.

## Alternatives weighed

- **Appending after the commit only**: a database failure in between
  loses the entry of a change that happened.
- **Grants only, or a hash without a key**: a database administrator
  can rewrite history unnoticed.
- **An external log or WORM storage**: one more service to run.
- **The work role keeps the chain key** and the database records its
  login: a taken-over work role appends entries under any actor, which
  `audit-verify` only attributes, not prevents.
- **The work role posts entries to the api's internal port**: a request
  outside the change's transaction, which a crash in between loses; the
  outbox commits with the change and the relay retries.
