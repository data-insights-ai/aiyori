# 0038 Documents

## Context

Longer shared texts (a postmortem, a report, what a channel is for) are
a file someone uploads or a message nobody else can edit. People,
agents and workflows should edit them together, offline too, and the
server must still search, export, hold and edit them. The editor is
Tiptap, which stands on ProseMirror.

## Decision

- A document is a page of blocks that belongs to one conversation, with
  that conversation's permissions; every channel has a channel document
  that new members see first.
- **People write together through ProseMirror's steps, which the server
  orders.** It moves a commit made on an older version over what came
  since, applies it to its own copy and stores it with its
  authenticated sender, and so searches, exports, holds and edits
  documents. The Go package that reads steps sits behind a port in
  `documents`; the browser's part is ours.
- **A live block names an operation; the module that owns the data
  brings the block.** A document holds no copy of the data.
- In an end-to-end encrypted channel every commit is sealed; the server
  orders and applies nothing, and devices move their own steps.

How it works, with the trial that decided it:
[Record, documents and polls](../explanation/documents-and-polls.md),
"Writing together"; data from outside:
[Data sets](../explanation/data-sets.md).

## Consequences

- The api reads what clients send with a young package; the port, the
  cross-test against the web app's editor and bounds on every commit
  hold that.
- The browser's part must never lose text; simulated sessions and
  browser scenarios are its tests.
- Words of people who type at the very same place at once may mix.
- A device offline longer than the server keeps commits (90 days, or the
  retention period) brings its text back as a new document.
- Undo of one change is as fine as a block, and refused where someone
  changed the block since.

## Alternatives

- **Yjs**: made for writing without a server. In the trial its binding
  to the editor lost letters when a paragraph was joined while someone
  typed in it, and lost a comment's place when its paragraph became a
  heading or a list; and one small update could hold the server for over
  a minute.
- **Operations on whole blocks**: people take turns in one paragraph.
- **A server that cannot read what it stores**: search, exports and
  holds would rest on what a client claims.
- **A second runtime** for the collaboration: one more thing to run and
  secure on every host.
