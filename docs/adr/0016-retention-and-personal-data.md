# 0016 Retention and personal data

## Context

The GDPR asks for storage limitation (Art. 5(1)(e)), access and
portability (Art. 15, 20) and erasure (Art. 17). All three touch every
module, so one owner asks the others.

## Decision

- `internal/compliance` sits above every module and asks each through
  its part of the personal-data slot (ADR 0018) what it exports, erases
  and expires. No module knows it.
- **Retention.** Messages follow the workspace's policy, kept for ever
  by default; a channel may only shorten it. A thread goes with its
  first message, so no reply is left without its thread. What derives
  from a message (notifications, record entries, summaries) goes with
  it or before it. A document (ADR 0038) keeps its message and the
  comment thread under it while it lives; its history follows the
  period, and a document unchanged for longer goes whole with its
  message. The channel document is the exception: its current content,
  message and comments stay while the channel exists, and only its
  history follows the period; a document that stops being the channel
  document follows the period again from then. While a document lives,
  deleting its message is refused; `deleteDocument` removes the
  document with its message and thread, and the channel document is
  only replaced, never deleted. Other data has its own period in the
  workspace's policy or the configuration; a draft goes once it was not
  saved for 90 days (`DRAFT_MAX_AGE`). A connected MCP tool's (ADR 0035)
  grant keeps one refresh-token record until it ends, to catch the reuse
  of any of its refresh tokens; the previous token and its sealed answer
  are kept for the retry only a minute; its requests to read
  for its owner, with their reason, and what its owner's messages
  offered it go a day after they stopped letting it read. The OAuth
  sweep runs every retention interval. What a legal hold covers
  is kept inside every removal (ADR 0023).
- **The audit log** is never pruned by the api (ADR 0011). The operator
  signs a cut with `aiyori audit-cut`, and `audit-prune` removes entries
  before it under its own login, which may only read and delete. The
  pruner holds no chain key and the api no right to delete, so neither
  alone can rewrite history.
- **Export.** `exportMyData` streams one JSON file with everything kept
  about the person (`PersonalDataExport`, each module's
  `x-personal-data`), never a token, hash, secret or credential.
- **Account deletion.** A person deletes their own account only from a
  recently signed-in browser session, so a session left open elsewhere
  cannot erase it; an admin deletes another's, never the last admin's.
  What acts in the person's name stops first, then their sign-in, keys,
  settings and private data go. Their messages, reactions and
  transcripts stay under an id that no longer resolves ("Removed
  account"); their assistants pass to the organization. A public
  channel they alone owned passes to the admins; a private or end-to-end
  encrypted one to its longest-standing remaining member who is an
  enabled person and no guest, since being admin opens no private
  conversation, and with nobody left it is archived. Each hand-over
  leaves a system message and an audit entry. Audit entries stay until
  retention (Art. 17(3)(e)).
  The deletion is recorded first and every step may run again.
- **Demo visitors** (`DEMO_MODE`) are erased the same way when their
  session ends, together with their messages and channels, and a demo
  instance keeps no audit log.

## Consequences

- Everyone signed in learns which ids belong to deleted accounts, and
  nothing else about them.
- Shortening a period removes old messages for good at the next sweep;
  the settings page says so.
- Nothing removes audit entries while the operator does not run the
  commands.

## Alternatives

- **Retention per module**: no deletion order and no one place for the
  policy and the export.
- **Soft deletion of messages**: keeps what the policy says to remove.
- **Deleting a person's messages with the account**: tears holes in
  others' conversations; the GDPR allows keeping them without the name.
- **The api removing audit entries**: one login that appends and
  deletes could rewrite history unnoticed.
