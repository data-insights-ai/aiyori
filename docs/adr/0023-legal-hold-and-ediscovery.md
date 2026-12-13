# 0023 Legal hold and eDiscovery

## Context

An organization under a duty to preserve must keep what a matter
covers, whatever retention (ADR 0016) or an erasure would remove, and
hand it to counsel in a form a review platform reads and a court can
trust. Data is removed for good in many places; a hold that one of them
does not ask, or asks outside its transaction, is no hold.

## Decision

- **The feature module `holds`** (ADR 0018) owns the holds and fills
  chat's and compliance's ports for what they keep. Neither core imports
  it.
- **A hold names** a matter, custodians, channels and an optional time
  range, never a search query. It keeps their messages with versions,
  reactions, acknowledgements, answers to buttons and forms, and files.
  A reaction or acknowledgement taken back from a message a hold covers
  leaves the chat as any other and stays for the hold, so the chat shows
  no one that a hold exists; deleting the message moves them and its
  answers out of the chat for the hold, like its text, so taking one
  back afterwards and a person's own export answer as for any deleted
  message. Answers are never taken back. Erasing an account moves its
  reactions, acknowledgements and answers on held messages out of the
  chat for the hold in the same way. Once no hold covers the message,
  the retention sweep deletes what was kept of it this way.
- **The compliance role** acts on holds and nothing else. An admin is
  not compliance by being admin; only an admin grants the role.
- **Every removal for good** takes the advisory lock `chat.holds`
  shared, asks the holds in its own transaction and deletes only the set
  it checked. The holds module takes the lock exclusively.
- **An erasure names what it keeps** (GDPR Art. 17(3)(e)), and a
  person's own export lists the holds that name them.
- Every step takes a reason, kept with the hold as its step in the
  holds schema, which only compliance accounts read; the audit log,
  which admins read, records the step by its id without the reason.
- **The export** is one zip: JSON Lines per conversation, the files, the
  same conversations as RSMF 2.0 (what review platforms import for
  chat), and a manifest of SHA-256 sums signed with Ed25519. It is
  downloaded once. An encrypted channel is exported as ciphertext (ADR
  0006).
- **The signing key** is derived from `INTEGRATION_KEY` and never
  stored; its public key is available through the API.

## Consequences

- Every new removal for good must take the lock shared and ask the holds
  in its transaction; a review checks it.
- Memory entries and summaries a hold kept stay until their own
  retention after the release.
- Changing `INTEGRATION_KEY` changes the signing key; earlier exports
  verify with the old public key, which counsel keeps with them.

## Alternatives

- **Holds by search query**: what a query matches changes with the index
  and the query language.
- **EDRM XML**: it describes documents, not conversations.
- **Held entries in the audit log**: a sealed cut removes every entry
  before its point (ADR 0016); keeping some would break the chain.
- **Asking the holds outside the removal's transaction**: a hold placed
  between check and delete would miss what it should keep.
