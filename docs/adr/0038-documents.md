# 0038 Documents

## Context

Longer shared texts (a postmortem, a report, what a channel is for) are
a file someone uploads or a message nobody else can edit. People,
agents and workflows should edit them together, offline too, and the
server must still search, export, hold and edit them. Go had no
mature Yjs implementation when this was weighed; two young pure-Go
ports and yrs exist.

## Decision

- A document is a page of blocks that belongs to one conversation, with
  that conversation's permissions; every channel has a channel document
  that new members see first.
- **A document is a Yjs document**, edited with Tiptap's collaboration
  extension. **The server holds it**: it stores every update with its
  authenticated sender, applies it to its own copy and so searches,
  exports, holds and edits it. The engine sits behind a port in
  `documents`, bounded inside apply; a spike picks between the two
  pure-Go ports and yrs on wazero.
- In an end-to-end encrypted channel every update is sealed and the
  server applies nothing.

How it works, together with the record and polls:
[Record, documents and polls](../explanation/documents-and-polls.md).

## Consequences

- The api parses what clients send with a young dependency; the port,
  our cross-test against the web app's `yjs` and fuzzing bound that.
- Undo of one change is as fine as a block, and refused where someone
  changed the block since.

## Alternatives

- **Operations ordered by the server**: people take turns in one
  paragraph, offline edits are refused, and encrypted channels need the
  server's order on ciphertext.
- **Updates the server cannot read**: search, exports and holds would
  rest on what a client claims.
- **A Node sidecar or yjs in V8**: a second runtime beside the api.
