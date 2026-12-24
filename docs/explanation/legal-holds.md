# Legal holds and eDiscovery

An organization under a duty to preserve must keep what a matter
covers, whatever retention (ADR 0016) or an erasure would remove, and
hand it to counsel in a form a review platform reads and a court can
trust. Data is removed for good in many places; a hold that one of them
does not ask, or asks outside its transaction, is no hold.

## Overview

- **The feature module `holds`** (ADR 0018) owns the holds and fills
  chat's and compliance's ports for what they keep. Neither core imports
  it.
- **A hold names** a matter, custodians, channels and an optional time
  range, never a search query. It keeps their messages with versions,
  reactions, acknowledgements, answers to buttons and forms, poll
  votes, and files, and the record of their
  conversations: decisions, action items and questions, and their
  documents ([Record, documents and polls](../explanation/documents-and-polls.md)),
  and the rows of their data sets ([Data sets](../explanation/data-sets.md)).
  A reaction or acknowledgement taken back from a message a hold covers
  leaves the chat as any other and stays for the hold, so the chat shows
  no one that a hold exists; deleting the message moves them and its
  answers out of the chat for the hold, like its text, so taking one
  back afterwards and a person's own export answer as for any deleted
  message. Answers are never taken back; a vote of an open poll whose
  votes are changeable is replaced, and the replaced vote leaves the
  chat for the hold with its time, as a reaction taken back does. Of an
  anonymous poll a hold keeps the counts and who voted, never a choice
  or a time: closing deletes the choices regardless ([Record, documents and polls](../explanation/documents-and-polls.md)). Where a
  hold covers an open anonymous poll, erasing a person who left its
  conversation keeps the note that they left (`chat.poll_leavers`, no
  poll, no vote), so closing names them; it goes once no anonymous poll
  there is open. Erasing
  an account moves its reactions, acknowledgements and answers on held
  messages out of the chat for the hold in the same way. Once no hold
  covers the message, the retention sweep deletes what was kept of it
  this way.
- **Other modules' content.** A module that keeps content of a
  conversation outside its messages answers the slot `module.Held` with
  what it keeps of a held conversation: `memory` the record's entries
  with their history. An entry is held with its message, when a
  custodian proposed, asked for or confirmed it, and, once its message
  is deleted, when the hold names its conversation. Before a held entry
  changes or leaves the record, `memory` copies what it was to
  `memory.kept_entries` in the same transaction, so the channel works as
  without a hold and shows no one that one exists. `documents` answers it
  with the documents, every version and commit of them and automation's
  edits, also a suggestion rejected and an edit undone or written over while the
  hold covered it, and of an encrypted channel's documents every sealed
  entry as ciphertext. A document is
  held when the hold names its conversation, when a custodian created it
  or wrote in it, when automation edited it for one, and with any message of its thread; retention then
  leaves all of it, and deleting it is refused with words that name no
  hold.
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
- **The export** is one zip: JSON Lines per conversation, with
  `record.jsonl` (each entry with every state it had, who changed or
  removed it and when), `documents-NNNNN.jsonl` (each document with its
  versions, commits and edits by automation, in parts as the messages are)
  and `data-sets-NNNNN.jsonl` (each row of the data sets, as it is and as
  it was, and each write that waits) beside the messages, the files, the same
  conversations as RSMF 2.0 (what review platforms import for chat), and
  a manifest of SHA-256 sums signed with Ed25519. It is downloaded once.
  It is written in steps of a few minutes, each saved with how far the
  file is, so its size has no bound and a deploy loses one step's work
  at most; messages written meanwhile may be in it or not.
  An anonymous poll is exported with its counts and its voters without
  times, never who chose what. An encrypted channel is exported as ciphertext (ADR
  0006): its messages, and of its documents who sealed which commit,
  snapshot, objection or choice when (lines of the type `sealed`, their
  field `ciphertext`); only a member's device can open it.
- **The signing key** is derived from `INTEGRATION_KEY` and never
  stored; its public key is available through the API.

## Consequences

- Every new removal for good must take the lock shared and ask the holds
  in its transaction; a review checks it.
- Memory entries and summaries a hold kept stay until their own
  retention after the release; the former states of entries go with the
  next retention sweep.
- Changing `INTEGRATION_KEY` changes the signing key; earlier exports
  verify with the old public key, which counsel keeps with them.

## Alternatives weighed

- **Holds by search query**: what a query matches changes with the index
  and the query language.
- **EDRM XML**: it describes documents, not conversations.
- **Held entries in the audit log**: a sealed cut removes every entry
  before its point (ADR 0016); keeping some would break the chain.
- **Asking the holds outside the removal's transaction**: a hold placed
  between check and delete would miss what it should keep.
