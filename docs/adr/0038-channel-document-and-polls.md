# 0038 Documents, the channel document and polls

## Context

A channel's state is spread over its messages. The record (decisions,
open questions, action items; `internal/modules/memory`) holds single
entries, but nothing says what the channel is for, which links matter
or what happened last week, and a new member reads back for an hour.
Longer shared texts (a postmortem, a report, a spec) are today a file
someone uploads or a message nobody else can edit. Teams also decide by
asking everyone, which is a message and a count of reactions: no single
choice, no deadline, no result. Polls were postponed as a plugin;
there is no plugin runtime (ADR 0018).

Four principles hold for this ADR and for ADR 0037 and ADR 0039:

- **Automation acts.** An assistant or a workflow changes things
  directly where the effect is reversible, visible and attributed. A
  person's approval is for what cannot be undone or leaves Aiyori, and
  for channels whose owners ask for it.
- **Open by default** within what the acting person may do. Admins
  narrow; nobody has to widen first.
- **Limits are defaults** an admin sets, under ceilings the operator
  sets.
- **Releases.** 0.5.0 brings polls. 0.6.0 brings documents that people,
  assistants and workflows edit, and their automatic upkeep on the
  workflow engine. Nothing stands in for the engine.

## Decision

### Words

| Word | Means |
|---|---|
| record | a channel's entries (`memory`) |
| entry | one thing the record keeps: a `decision`, a `question` (open until answered) or an `actionItem` (owner, due date, open until done) |
| document | a page of blocks that belongs to a conversation |
| channel document | the one document a channel shows first; every channel has one |
| block | one part of a document: text, or a live block that shows data kept elsewhere |
| section | a heading block and the blocks under it, up to the next heading of its level |
| by | who made a change: a person, or an assistant or workflow, named with its run. Every change of an entry or a document carries it |
| autonomy | a channel's setting for automation: `act` (default) or `propose` |
| proposal | a change by automation in a channel set to `propose`, or from foreign input (see Autonomy): shown, not yet in effect, until a person accepts or rejects it |
| confirmation | a person's mark on an entry that it is right (`state: confirmed`). Only a person gives it. An entry by automation in a channel set to `act` is in effect without it, unless it is from foreign input (see Autonomy); a proposal is confirmed by accepting it |
| approval | a named person's yes or no that lets a run or a workflow go on, for an effect that cannot be undone or leaves Aiyori (ADR 0037) |
| tool confirmation | the asker's yes to one tool call (ADR 0031) |

### Autonomy

- **A channel's autonomy** is a setting of the conversation in chat,
  which `memory`, `documents`, `assistant` and `workflows` read. With
  `act`, an entry or an edit by an assistant or a workflow is in effect
  at once. With `propose`, it is a proposal. The channel's owners
  choose; admins set the workspace's default in chat's workspace
  settings (`updateWorkspaceSettings`) and may hold every channel to
  `propose` there.
  A workflow has the same setting of its own, and `propose` on either
  wins (ADR 0037).
- **What makes acting safe is the same everywhere**: the change is
  marked with its `by` ("by assistant Ann's helper", "by workflow
  Standup"), the place shows it (the document's and the record's
  history, the channel's event), the previous state is kept, and one
  action undoes it (`restoreDocumentVersion`, reverting or deleting the
  entry). Whoever may post in the channel edits or undoes it.
- **The record keeps its states.** `state` keeps its meaning: an entry
  is `proposed` until a person confirms it, and only a person makes it
  `confirmed`. A new field `inEffect` says whether an entry counts: a
  confirmed entry does, and so does one by automation in an `act`
  channel, with its `by`, while it is still `proposed`, unless it is
  from foreign input (below). An assistant reads the entries in effect
  with their `by` and whether a person confirmed them, as material.
  `propose_entries` keeps its name and creates entries in effect or
  proposals by the channel's setting and the foreign-input rule.
- **Writing tools inside the conversation.** `propose_entries`,
  `create_document` and `edit_document` change only the conversation's
  record and documents, marked, shown and undone as above. Under ADR
  0031 they are reversible writes inside the conversation: they ask
  nobody, follow the channel's autonomy instead of trust rules, and run
  in unattended runs (a task, upkeep, a workflow's assistant step).
- **Foreign input does not act unseen.** In an `act` channel, an entry
  or a document edit by automation becomes a proposal when it carries a
  URL or a mention that appears only in text no person who may post in
  the channel wrote. The comparison is against the material of the run
  that wrote it: the trigger's payload, the messages it read, tool
  results, files and relayed text. A URL or mention is foreign when it
  appears there only in text no such person wrote (a webhook's body or
  message, a message relayed from a shared channel, a file, a tool
  result, an assistant's own earlier output). URLs are compared after
  normalising: scheme and host in lower case, without fragment and
  trailing slash. An action item's owner that automation chose counts
  as a mention. This holds for entries from 0.5.0 (an `entry` step,
  `propose_entries`) and for documents from 0.6.0. The proposal names
  where the URL or mention came from only as far as every reader of the
  channel may see it: a message of the channel by its id, anything else
  (another channel's message or file the run reached through the asking
  person's access, a tool or connector result, a trigger's value, a
  workflow's step) by its kind alone, since its name or id would tell the
  channel's readers of what they cannot open. Text written by
  automation keeps a visible mark ("by assistant Ann's helper") in the
  rendered document until a person edits it.
- **Posting, notifying and reminding** inside Aiyori count as
  reversible and visible. Nothing in this ADR needs an approval; ADR
  0037 names the steps that do.

### Documents

- **A module `documents`** (its schema, contract fragment and kill switch
  have its name): it owns data and
  can be switched off. It imports no feature module. `memory` keeps the
  record and nothing of documents.
- **A document belongs to one conversation** and is created by a
  message there, in the channel or a thread, which shows it as a card
  and opens it. Its permissions are the conversation's: who reads the
  conversation reads it, who may post edits it. People, assistants
  (tools `create_document`, `edit_document`), workflows (a step) and
  templates (a part) create one through the same operation.
- **Content.** A document is a Yjs document whose content is the
  tree Tiptap edits: blocks (heading, paragraph, list, table, code,
  quote, callout) with text, marks and the same mentions as a message.
  For the API, search, exports and assistants the server reads that
  tree and writes it as Markdown, with an allow-list of nodes: what the
  schema does not know is dropped on reading. A mention in a block
  notifies as one in a message.
- **Live blocks are references, never copies.** `entries` (a channel's
  entries by kind and state), `poll` (a poll's question and results),
  `query` (a `searchWorkspace` call whose parameters the block stores)
  and `recent` (upkeep's digest). The reader's
  client resolves a live block through the operation it names, with the
  reader's own rights; `getDocument` with `format=markdown` writes each
  as a link with that operation's name, for agents. So a document shows
  no one what they may not read, and nothing goes stale.
- **Editing is a CRDT: Yjs** ("Collaboration engine" below). The
  editor is Tiptap, already the composer's, with its collaboration
  extension. Two people typing in one paragraph merge letter by letter,
  and edits made offline merge when the device is back.
- **The server holds the document.** It stores every update with who
  sent it and when, applies it to its own copy through a Go
  implementation of Yjs, and so searches, exports and holds documents
  and lets the API, assistants and workflows edit them: an
  `editDocument` call names blocks and Markdown, and the server writes
  the change as a Yjs update of its own, with its `by`. Yjs does not
  authenticate who wrote what inside an update, so `by` is the sender
  the server authenticated, kept beside the update.
- **Realtime.** A client sends its updates with `sendDocumentUpdates`.
  `document.changed` with the document's id and position goes to the
  conversation's topic, and clients fetch what they miss by their state
  vector (`listDocumentUpdates`). The browser never polls and the event
  carries no content. Who is in a document and where their cursor is
  (Yjs awareness) goes the way typing does, outside the outbox
  (ADR 0007).
- **Versions.** The server keeps a version, the merged state at that
  point, when edits pause and every 200 updates. `listDocumentVersions`
  names each with its time and the `by` of what changed since.
  `restoreDocumentVersion` writes the old content as a new update, so a
  restore is itself in the history. Undoing one change of an assistant
  or a workflow puts the blocks it touched back to the version before
  it. When someone else changed one of those blocks since, the undo is
  refused and names the blocks; the person then restores a version or
  edits by hand.
- **Comments** are replies in the thread of the document's message,
  each anchored to a place in the document by a Yjs relative position,
  which stays the same place while people edit around it. Mentions,
  notifications, search and holds of comments are chat's; their
  retention is the document's (below).
- **Proposals in a document.** A proposal is stored as the
  `editDocument` request (blocks and Markdown), not as a Yjs update:
  the updates of one Yjs client follow each other, so a deleted update
  would block every later one. The editor shows the proposal as a
  suggestion. A person who may post accepts it, and only then the
  server writes the update against the current state, with the
  automation's `by` and the person who accepted; or rejects it, and the
  request is deleted. A proposal whose blocks are gone is refused on
  accepting and says which.
- **Search.** Chat's search defines a narrow port for texts a
  conversation keeps outside messages; `documents` fills it with text
  blocks and titles, `memory` with entries. The search filters by the
  audience's conversations before it asks, and a hit links to the block.
- **Retention.** A document's stored updates and versions follow the
  conversation's period from when each was written: older ones are
  merged into one state, which holds the current content and none of
  the text deleted since (Yjs frees deleted content). The document's
  message and its comment thread are kept while the document lives. A
  document whose last change is older than the period goes as a whole,
  with its message and thread. The channel document is the exception
  below (ADR 0016).
- **Deleting.** While a document lives, deleting its message is
  refused (409). `deleteDocument` removes the document with its message
  and thread, under the holds lock (ADR 0023). The channel document
  cannot be deleted, only replaced with `setChannelDocument`. Only the
  document's creator, the channel's owners and admins delete one; no
  assistant tool or workflow step deletes a document.
- **Legal holds and eDiscovery** follow ADR 0023: a held document is
  kept with every version and update, each removal takes the holds lock
  shared and asks in its transaction, and the new slot `module.Held`
  lets the holds module ask `documents` and `memory` for what they keep
  of a held conversation (`documents.jsonl`, `record.jsonl`).
- **Personal data.** A person's export lists the documents they
  created and the updates they sent (`documentChanges`); erasure drops
  the name and keeps the text, as for messages of a channel.
- **Not an assistant's workspace file** (ADR 0030): that stays a file
  of one conversation's sandbox. An assistant that wants people to edit
  its result creates a document.

### Collaboration engine

The choice was between Yjs and operations the server orders (insert,
move, delete or replace a block, each given the document's next
position; a second writer of one block answers 409 and replays).

| | Yjs | Ordered operations |
|---|---|---|
| Two people in one paragraph | merge letter by letter | take turns |
| Editor | Tiptap's own collaboration extension (`@tiptap/extension-collaboration`, `@tiptap/y-tiptap`, MIT) | a binding of our own from editor steps to operations, whose convergence we would have to prove |
| Server reads and writes | through a Go implementation of Yjs, a dependency | natively |
| Who changed what | per update, by the authenticated sender | per block |
| Undo of one change | the touched blocks, from the version before | exact |
| Offline edits | merge | are refused or replayed |
| Encrypted channels | updates commute: devices merge them in any order, a snapshot is one update, and a device that holds more than a snapshot sends the difference | needs the server's order on ciphertext, and a wrong snapshot loses edits |
| Format | Yjs's, with three independent implementations | ours alone |

Yjs wins on everything people feel while writing and in encrypted
channels. Its one cost is the dependency in the api, and that cost is
real but bounded.

**Go implementations**, as found on 2026-12-14; conformance, fuzzing
and speed are each project's own statements, read from its repository
and not yet measured by us:

| | Kind | Activity | Formats and types | Tests | Untrusted input |
|---|---|---|---|---|---|
| [Deln0r/ygo](https://github.com/Deln0r/ygo) | pure Go, MIT, one dependency in the core (a WebSocket library) | since May 2026, v1.71, about 580 commits, one maintainer, no open issue | updates V1 and V2, y-protocols sync and awareness, Text with formatting, Map, Array, XmlFragment/Element/Text, snapshots, GC, undo, relative positions | 1,022 fixtures from `yjs@13.6.33` in both directions, fixtures from `y-prosemirror` and Hocuspocus's Tiptap transformer, a differential fuzzer against yjs (300 seeds per push, 30,000 nightly) | every count in the decoders bounded by the input's length; decode and apply fuzzed nightly |
| [reearth/ygo](https://github.com/reearth/ygo) | pure Go, MIT; the one module also requires Redis, SQLite and WebSocket packages | since March 2026, v1.61, about 590 commits, one main author of six, an organization that says it runs it in production; 33 open issues, 7 of them bugs | the same set | fixtures from `yjs@13.6.30`, a differential fuzzer; open: 2 of 1,000 fuzz seeds differ from yjs with GC on ([#444](https://github.com/reearth/ygo/issues/444)), a quadratic step on applying ([#273](https://github.com/reearth/ygo/issues/273)) | documented caps (update size, items per update, pending queue, recursion depth), a security contact |
| [ttab/goyjs](https://github.com/ttab/goyjs) | [yrs](https://github.com/y-crdt/y-crdt) (Rust, MIT, v0.28) compiled to WebAssembly and run by wazero: no cgo | September 2026, v0.1, one author | what yrs has; reads and batched writes of all types | a Node harness against `yjs` | a panic in yrs is a trap that returns an error |
| [antst/go-yjs](https://github.com/antst/go-yjs), [skyterra/y-crdt](https://github.com/skyterra/y-crdt) | pure Go, MIT | v0.1, quiet since September 2026; no release, V2 missing | partial | compatibility tests | not stated |
| [boourns/yjsgo](https://github.com/boourns/yjsgo), yrs through cgo ([caisy-io/ygo](https://github.com/caisy-io/ygo), [dbesio/ygo](https://github.com/dbesio/ygo)) | yjs in V8, or Rust through cgo | proofs of concept, the cgo ones without a license | | | |

Both pure-Go ports are on the Yjs project's own
[list of ports](https://docs.yjs.dev/ecosystem/ports-to-other-languages).
Both are months old, move fast and depend on one person; neither has an
outside audit. Deln0r/ygo measures the B4 editing trace (260,000
edits) at 0.9 s to apply and 223 KB encoded, the same size as yjs.

- **The engine sits behind a port.** `documents` defines what it needs
  (apply an update, merge, diff by state vector, read the tree, write
  blocks, relative positions) and one adapter fills it. Because the
  format is Yjs's, the adapter can change to the other port or to yrs
  on wazero without touching stored documents.
- **The engine is Deln0r/ygo, once a spike confirms it**, as the first
  step of the documents phase: both pure-Go ports run our own
  cross-test, in which the web app's real `yjs` and `@tiptap/y-tiptap`
  and the Go side exchange updates of our schema and compare bytes and
  content, plus our own fuzz targets on decode and apply. A port holds
  when it passes both and meets the bounds below inside the engine. If
  both hold, Deln0r/ygo is taken for its single dependency and its
  Tiptap fixtures; if only reearth/ygo holds, that one; if neither, yrs
  on wazero with its memory capped.
- **Applying is bounded inside the engine.** A Go deadline does not stop
  a decoder that never checks it, and `recover` catches neither a stack
  overflow nor running out of memory. So the spike accepts a port only
  with caps on recursion depth, items per update and the pending queue,
  and with cancellation checked inside apply. An update is also limited
  in size before it is parsed, and a document in size and blocks after
  it; an update that fails is refused and the stored document
  untouched. The dependency is pinned, updated by a reviewed diff, and
  the cross-test and fuzz corpus run in `make test`.
- **A Yjs client id belongs to one sender.** The server records which
  sender first used a client id in a document and refuses another
  sender's update under it, so nobody writes inside the CRDT under
  someone else's id.

### The channel document

- **Every channel has one**, created on first use with a default
  layout: Purpose (text), Decisions, Open questions and Action items
  (live `entries` blocks), Links and files (text) and Recently (live
  `recent`). Its message is an ordinary card message,
  so people comment in its thread; a system message could not be
  replied to (ADR 0024). The message is posted with the document, in
  the name of the person who first opens it, whose action created it.
  Owners change the layout like any document and may set another
  document of the channel in its place (`setChannelDocument`).
- **New members see it first**: a member with no read position in the
  channel opens it on the document. The server keeps no state for it.
- **Does its content expire?** A channel with a retention period of,
  say, 90 days deletes messages older than that. The question is
  whether the channel document's current text is such content. Two
  answers are possible: the current text of a section expires 90 days
  after it was last edited, like a message, so a purpose nobody touched
  disappears; or the current text stays while the channel exists and
  only its history (older versions and updates) expires after 90
  days. This ADR takes the second: the document is the channel's
  description, like its name and topic, which retention does not
  touch, and a page that empties itself helps no new member. A person
  who writes into it what must expire removes it there, and the removed
  text then expires with the history. Its message and comment thread
  stay with it. `setChannelDocument` moves this exception to the new
  channel document; the replaced one follows the period again, counted
  from then.

### Upkeep (0.6.0)

- **A built-in workflow** (ADR 0037): the trigger `quiet` and one
  assistant step of the run kind `upkeep`. `documents` and `memory`
  build no scheduler.
- **The run** reads the messages since its last run, the channel
  document and the record, as material. It adds and closes entries
  (`propose_entries`), edits the document's text blocks
  (`edit_document`) and writes the digest the `recent` block shows. It
  posts, reacts and asks nobody. By the channel's autonomy its changes
  are in effect or proposals; the digest is never a proposal: it is
  marked as written by the assistant, replaced by each run and read by
  no assistant as fact.
- **Debounced with a guaranteed latest start.** The `quiet` trigger
  fires once the channel was quiet after new messages of people, and at
  the latest a set time after the first of them, however busy the
  channel is (ADR 0037).
- **Its switch and thresholds are the workflow's.** The channel's
  owners switch upkeep on, choose the assistant that keeps the document
  and set `quietMinutes`, `minMessages` and `maxWaitMinutes` on the
  built-in workflow in the channel's list of workflows, where its run
  history and cost are shown too (ADR 0037). `documents` and `memory`
  have no setting or operation for it, and its runs count against the
  workflows' bounds.
- **The channel side pays** (`billing.ResolvePayer`, as observe mode).
  At a cap or a billing refusal it pauses and says why.

### Polls

- **A poll is a message with a form** (chat's `forms`), in a part
  `polls` of chat, not a module: it is posted in the message's
  transaction and its votes are kept, exported, erased and held as a
  form's answers are, with no new removal path except an anonymous
  poll's closing (below).
- **The question is the message's text**, so search, notifications
  and the export show it. `postMessage` takes `poll`: 2 to 20 options,
  single or multiple choice, an optional `closesAt` and `remindAt`,
  and two modes:

  | Mode | Values |
  |---|---|
  | `votes` | `changeable` until the poll closes (default), or `final` |
  | `ballot` | `open` (default): every reader sees who chose what; or `anonymous` |

- **Voting** is `answerInteraction`; the stored form is derived from
  the poll, so a client that knows forms but not polls still works.
  Only people vote: a person's own API key, directly or through MCP,
  is the person and votes; an account that is no person (an assistant,
  an integration's or a workflow's account, a person's service account,
  a connected tool) gets 403, checked as the vote comes in, so every
  count is people's whatever the ballot keeps of who voted. A poll's
  question takes no edit once someone voted (409).
  `Message.interaction.poll` adds the options with their counts, the
  number of voters and the caller's own choice; on an anonymous poll
  only that the caller voted, so nothing that reads as them (a key, a
  tool reading as its owner, a kept answer) carries a choice. An open
  poll's results are live (clients refetch on the event). An anonymous
  poll shows no count and not how many voted while it is open: any
  shown count that changed would tell, by the difference, how the
  latest voters chose, and a voter who changes their vote could time
  that. Closing shows how many voted and, where at least three did,
  the votes of each option; with fewer, never.
- **A changed vote** is `answerInteraction` with `replace: true`,
  accepted only on a poll whose votes are `changeable`; without it a
  second answer is 409, as for every form. It replaces the earlier
  vote. On an open poll a legal hold covers, each replaced vote leaves
  the chat for the hold with its time, as a reaction taken back does
  (ADR 0023): the hold has the whole sequence, the chat the current
  vote.
- **An open poll's vote** is an answer like any form's:
  `interaction.answered` to the conversation, the answer to the sender
  (an assistant's thread, a webhook), audited.
- **An anonymous poll's vote** goes to no sender, assistant or webhook
  and emits no event. While the poll is open no row names a voter: a
  vote is a row under a key, an HMAC-SHA256 of the person under a
  random secret of the poll, made at its first vote and stored sealed
  under `SECRETS_KEK` (`rekey` re-wraps it), so only the api derives a
  key. A `changeable` vote's row holds the choice; a `final` vote's is
  a bare marker, its choice only an increment of a per-option counter,
  so no row holds it. Whether the caller voted, whom a reminder reaches
  and a person's export are found in the api by deriving keys. Only
  people vote on an anonymous poll: a service account's or an
  assistant's vote is refused (403). Counts kept apart for such
  accounts would show the choice of the few that voted, so every count
  is people's by construction and the outcome needs no flag per ballot.
  Closing derives who voted by trying the key of everyone who could
  have: the conversation's members, and everyone whose membership went
  while an anonymous poll in it was open, however it went (left or
  removed, whose system message retention may remove). A trigger on the
  memberships notes those in `chat.poll_leavers`, by conversation and
  person, naming no poll or vote. A trigger on `chat.anonymous_polls`
  deletes a conversation's notes once no anonymous poll there is open
  (closed, deleted, released); they go with the conversation, and with
  the person's erasure or a demo visitor's forgetting, except where a
  hold covers an open anonymous poll there. A vote needs membership,
  so nobody else voted, and a hold that keeps a vote keeps who cast it.
  Closing writes the
  voters sorted and without times, adds the choices to the counters,
  writes every counter anew and deletes the keys and the secret; it
  takes `chat.holds` shared like every other and deletes regardless,
  because no hold keeps an anonymous choice. The audit then writes one
  entry per voter, that the person voted, never the choice or when. A
  hold keeps an anonymous poll's counts as closing shows them and who
  voted, without times; its export of an open poll derives the voters
  in the api.

  So the database alone, a dump, a WAL file or a base backup without
  `SECRETS_KEK` names no voter of an open poll, and no join, not even
  by the transaction that wrote two rows (`xmin`), links a user id to
  a choice. A `final` vote writes its marker and its counter increment
  in one transaction, so until vacuum reuses their space the WAL and
  dead row versions keep which counter version a marker came with;
  naming the voter of that marker still takes `SECRETS_KEK`. The order
  and timing of transactions are not hidden: whoever watches the
  database's activity or its WAL while votes come in sees when each
  vote's transaction ran, next to whatever else that person did then,
  so the database protects the link only from someone who reads it
  afterwards. A vote with an `Idempotency-Key` takes no key, so nothing
  records who asked beside it. Until
  closing, someone with the database and `SECRETS_KEK`, or with the
  api's memory, could link voter and choice, and the poll says so
  (`linkable`). The work role, which answers for assistants and
  records decisions, has no `SECRETS_KEK` and reads no ballot table:
  it reads a closed poll's tally and whether a poll has votes through
  two views. The sender, admins, the API, a person's export and a
  hold's export never see who chose what. An erasure locks every open
  anonymous poll with votes first, as which of them its person voted
  on is known only by trying their key, so a closing waits for it;
  their choice stays counted under no key, and how many voted at
  closing counts them as a number. Where a hold covers the poll, the
  vote stays under its key, and closing names them.
- **Closing.** The sender or a channel owner closes a poll; the api's
  poll round closes it at `closesAt`. At `remindAt` the round notifies,
  once, those who may vote and have not by then, by each person's
  notification settings; not in a large conversation (ADR 0032). A vote
  settles the reminder at once, but on an anonymous poll, where the time
  it was settled would tell when the person voted: its closing settles
  the reminder for everyone it went to. A rollback to a release before
  anonymous polls closes every open one first (`aiyori
  close-anonymous-polls`, run by both deploy scripts).
- **Outcome.** Closing writes the event `poll.closed` with the
  message's id. With `recordsDecision` (default on), `memory` hears it
  and adds a decision with `by` "poll": the question, the option with
  the most votes, the counts, linked to the poll. It rests on people's
  votes alone (Voting); an anonymous poll's are its tally as closing
  sealed it. A tie, no vote, or a ballot that is not open with fewer
  than three voters (whose result would tell how each voted) adds
  nothing; the workflow step reads its winner by the same
  rule. In a `propose` channel it is a proposal. In an `act`
  channel it is a proposal too when the poll's sender is no person (an
  assistant's `create_poll`, an integration) and its question carries
  any URL or mention: every one in such a question counts as foreign,
  with no run's material compared ("Foreign input does not act
  unseen"). This works with assistants
  and workflows switched off.
- **In a workflow** (ADR 0037) the step `poll` posts a message with
  `poll` and waits for `poll.closed`; the trigger `poll` starts on it.
  The engine counts nothing itself. A question with free answers (a
  standup's) is the step `ask` with a form; a poll is for a choice.
- **Where people start one.** The composer's "+" opens a dialog
  (chat's feature, folder `polls`); `/poll Question | A | B` is a
  built-in command run on the server with the defaults; the API and
  MCP through `postMessage`. Assistants get the tool `create_poll`,
  which makes their open answer the poll, as `show_form` puts a form on
  it: the work role, where assistants answer, writes only their
  answers. The question names the poll's choice; the answer's text is
  what the assistant writes. One poll per answer, and none beside a
  form. It follows ADR 0031 as posting a message does.
- **Accessibility and phone.** Options are a radio or checkbox group in
  a `fieldset` named by the question; each result is text ("3 of 7
  votes, 43 %") beside its bar; a count that changes is announced
  politely; the dialog and the poll use the design system's components
  and stack at phone width.

### End-to-end encrypted channels

The server cannot read these (ADR 0006), so each feature is done by the
members' devices, with the server storing and bounding ciphertext.

**Documents, sealed.**

- Every Yjs update is an MLS application message of the channel's
  group, sealed by the editing device; the title is part of the
  content. The server stores it with the document's id in clear and a
  position, only in the current epoch, as for sealed messages, and
  bounds its size and rate; it applies nothing. Devices merge updates
  in whatever order they arrive, which is what a CRDT is for.
- **History across epochs.** A member added in epoch N cannot open
  updates sealed before it. So at each epoch change the server marks
  the channel's documents as waiting, and the first device of a member
  that holds a document seals its whole state, which in Yjs is one
  update, in the new epoch. The server takes one such snapshot per
  document and epoch. A new member starts from it; what was before
  stays closed to them, as messages do ("from when you joined"). A
  person's own new device reads history from their key backup, as for
  messages.
- **A snapshot cannot lose edits.** Its author is a member who could
  have left something out, by fault or on purpose. Every other device
  that holds the document compares the snapshot's state vector with its
  own, sends what the snapshot lacks as a new sealed update, and tells
  the channel when content it holds was missing.
- Retention deletes sealed updates a snapshot covers once they are
  older than the period. A hold keeps them and the export contains them
  as ciphertext. Search over them is the device's local index.
- Live blocks: `poll` works, tallied on the device. `entries`, `query`
  and `recent` need the server's reading and show that they are not
  available here.
- An assistant in an encrypted channel, and so upkeep there, is not
  decided here; that comes after the outside review and rewrites ADR
  0006 then.

**Polls, sealed.**

- Question and options are sealed in the poll's message. In clear the
  server gets only the poll's id, its modes and `closesAt`.
- **Open ballots.** A ballot names the poll in clear. The server takes
  one ballot per member (a later one replaces it where votes are
  changeable; a hold keeps the replaced ciphertexts) and none after
  `closesAt`. Devices tally. The server learns who voted and when,
  never what.
- **How a ballot is sealed.** Not as an MLS application message: those
  share the sender's message ratchet, which keeps only a few skipped
  keys, so a device that read its sender's later messages first could
  no longer open the ballot, and devices would count differently. A
  ballot is sealed with AES-256-GCM under the epoch's
  MLS-Exporter("aiyori ballot") secret (RFC 9420, 8.5), bound to the
  channel, the group's generation, the epoch and the voter's leaf, and
  signed by that leaf's MLS signature key. A device opens it whenever
  it lists it, checks the signature against the leaf of that epoch,
  and takes the sender from that leaf's credential, never from whom the
  server names. Bytes that are no such ballot (a message's ciphertext
  handed in as one) open as none and spend no key; a ballot posted as a
  message opens as no message.
- **What a device counts.** Every listed ballot passes these checks, in
  this order, in one function (`admit` in
  `web/src/features/encryption/crypto/ballots/admit.ts`), whether the
  device opens it now or kept it, or restored it from the backup; the
  tally then counts across ballots.
  1. Its bytes are a ballot's envelope; otherwise dropped.
  2. The device knows the poll message's epoch and synced the group
     just now; otherwise it counts the ballot as one it cannot open. A
     kept verdict never stands in for today's trust.
  3. It was sealed in the poll's epoch or later; otherwise dropped: a
     member removed since may still hold an earlier epoch's secret.
  4. It opens with its epoch's ballot secret and carries the signature
     of the leaf it names, as a ballot's kind; dropped where it opens as
     none, counted as one it cannot open where the device lacks that
     epoch's secret.
  5. The leaf's credential names the voter the server lists it under.
  6. That device was trusted in the ballot's epoch, and its person in
     the group by a member's add then.
  7. That device is trusted now as its person's: a removed member's or
     a revoked device's ballot stops counting, on every device alike.
  8. It names this poll.
  9. Its choice is one the poll offers: at least one option, each once,
     one only where the poll takes one.

  Across ballots (`tally`): a ciphertext already counted is dropped as a
  repeat, and of one voter's two the one sealed later counts. The server
  takes a ballot only in the group's current epoch from a member; it
  does not read the epoch inside, as checks 3 and 7 leave a sender
  nothing an older epoch would give.
- **How long a secret stays.** A device keeps an epoch's ballot secret
  until 7 days after it reached a later epoch of the channel's group, in
  that generation or a later one after a reset, writing it
  anew where a state of the same epoch gives another, and erases all of
  a channel's once the server no longer lists it as a member or its
  state ends. It sweeps a channel's secrets as it records an epoch or
  shows a poll, and every channel's as the engine starts, so a quiet
  channel keeps none past the window. A state of an earlier generation,
  walked forward through the server's commits to read that generation's
  messages, gives no ballot secret: the device has a secret of a later
  generation. A ballot it opened stays opened in its store and goes to
  the key backup like a message, so a person's restored device knows
  it. Devices open a poll's ballots as the poll is shown; one listed
  only after its epoch's secret went counts as one this device cannot
  open, apart and never guessed.
- **The trade-off.** MLS forgets a message's key once used; a ballot
  secret stays up to the grace window, so whoever takes a device's
  store can open the ballots of its recent epochs, also those it had
  not listed yet. Older ones only as the store holds them opened, as it
  holds opened messages; unlike unread messages of an archived
  generation, which the archived state and the server's commits still
  open, an earlier generation's ballots are not opened anew. A device
  that was behind at a reset therefore counts that generation's ballots
  it had not reached as ones it cannot open. A shorter window would make
  a device that was away count fewer ballots than the others.
- **Anonymous ballots** use blind signatures (RFC 9474). Each member's
  device asks the server once per poll to sign a blinded token; the
  request is signed by the device and listed for the group, so everyone
  counts how many tokens exist and for whom. The device later sends its
  ballot with the unblinded token over a request without session,
  encrypted under a key derived from the group's exporter secret
  instead of as an MLS message, which would name its leaf. The server
  takes one ballot per token (the latest where votes are changeable)
  and none after `closesAt`; devices verify each token, drop a ballot
  that is no valid choice and tally. Neither the server nor a member
  links a ballot to a person; the server cannot add ballots without a
  member's signed request showing up in the list.
- **What it does not hide.** The server sees the address and time of
  the request that brings a ballot; devices wait a random time before
  sending. In a group of three, two members who compare notes know the
  third's vote: counts show only at closing and from three ballots on,
  as above. Of open ballots the server can withhold a ballot from the
  list, or put back one its voter replaced, as it can withhold any
  message: devices see only what it lists. The server does not compare a
  ballot with the channel's messages or other ballots, so a member can
  hand in a message's ciphertext, or another's ballot, as theirs;
  devices drop it, holding each ballot to its leaf's credential and the
  poll inside.
- **Evaluated and not used.** A tally by threshold decryption with a
  zero-knowledge proof per ballot (Helios, ElectionGuard) would also
  hide single ballots from the members' devices. Unlinkable ballots
  already give anonymity, and since devices open every ballot they
  check validity directly, so no proof is needed. No audited library
  for the browser offers it; building it on audited curve primitives
  (`@noble/curves`) would be a protocol of our own. Linkable ring
  signatures would need no issuer, with the same lack of a library.
- **Libraries.** RFC 9474 in Go: `github.com/cloudflare/circl`
  (`blindsign/blindrsa`); in the browser: `@cloudflare/blindrsa-ts` on
  WebCrypto. Both are named from their documentation and neither has a
  published audit we know of, like ts-mls; their state, maintenance
  and audits are checked again when that phase starts.
- **Review first.** The anonymous sealed poll ships only after an
  outside review of its design.

**Phases.**

| Release | Encrypted channels get |
|---|---|
| 0.5.0 | sealed polls with open ballots, changeable or final |
| 0.6.0 | sealed documents with snapshots per epoch |
| after the review | anonymous sealed polls |

Until its phase a feature shows in an encrypted channel when it comes,
not that it is missing for good.

### Limits

Each is a default an admin changes, up to a ceiling from the operator's
configuration: a poll's in chat's workspace settings, a document's
with `setDocumentPolicy`.

| Limit | Default | Ceiling |
|---|---|---|
| options of a poll | 20 | 20 (the form's catalog) |
| documents per conversation | 200 | `DOCUMENTS_MAX_PER_CONVERSATION` |
| blocks per document, size of a document's state | 2,000, 2 MiB | `DOCUMENTS_MAX_BLOCKS`, `DOCUMENTS_MAX_STATE_BYTES` |
| size of one update, updates per person and minute | 256 KiB, 600 | `DOCUMENTS_MAX_UPDATE_BYTES`, `DOCUMENTS_MAX_UPDATES_PER_MINUTE` |

`setDocumentPolicy` also narrows who creates documents (default:
whoever may post). Who creates polls (the same default) and the
default autonomy are chat's workspace settings.

### API, compatibility and rollback

Every function is an operation, usable with an API key and through MCP
`call_api`, among them `getDocument`, `editDocument`,
`sendDocumentUpdates`, `listDocumentUpdates`, `listDocumentVersions`,
`restoreDocumentVersion`, `setChannelDocument`, `setDocumentPolicy` and
`deleteDocument`; the MCP task tools `create_document`, `edit_document` and
`create_poll` are the assistants' tools declared once. Tag `documents`
with the scopes `documents:read` and `documents:write`, within a key's
channels.

All of it is additive (ADR 0033): new operations, fields, events and
a request flag; `state` of entries and the 409 of a second answer keep
their meaning. Migrations expand only: a new schema `documents`, new
columns and tables in `chat` and `memory`. The release before
ignores them. Rolled back from 0.5 to 0.4, a poll shows as a form whose
votes are kept and counted again by 0.5, and an entry by automation
shows as a proposal; rolled back from 0.6 to 0.5, documents are not
served and lose nothing. An anonymous poll is then an ordinary
form: 0.4 stores each vote as an answer with its voter, which its
readers and its sender see, so the rollback closes every open
anonymous poll first, with the newer release's `aiyori
close-anonymous-polls`: Compose's `deploy.sh rollback` and the
Kubernetes `deploy.sh` on its way back or to an older version. A
closing that fails warns and never stops the rollback.

## Phases

1. **0.5.0, polls**: the part in chat, all four modes, the dialog,
   `/poll`, `create_poll`, the decision on closing, sealed polls with
   open ballots. The channel's autonomy and the record's `by` and
   `inEffect` come with ADR 0037's 0.5.0, for its `entry` step and
   the poll's decision.
2. **0.6.0, documents**: first the spike that picks the Yjs engine;
   then the module, updates and versions, comments, live blocks, the
   channel document, autonomy in documents (suggestions, foreign
   input, undo of one change), search, retention, `module.Held`.
3. **0.6.0, upkeep and sealed documents**: upkeep on the workflow
   engine with `recent`; sealed documents.
4. **After the review**: anonymous sealed polls.

## Consequences

- `BACKLOG.md` and the product page lose polls from what is postponed.
- In an `act` channel, confirmation no longer decides whether an entry
  counts; `inEffect` does. What an assistant wrote counts until someone
  undoes it, unless it is from foreign input (see Autonomy), so the `by` mark, the history and the undo carry the trust
  the gate carried.
- `module.Held`, the search port and the channel's autonomy are new
  parts of the core, which ADR 0037 and ADR 0039 use too.
- The api gets a Yjs implementation as a dependency that parses what
  clients send. The ports that exist are young and rest on one person
  each; the port in `documents`, our own cross-test and fuzzing, and
  yrs as a third implementation of the same format are what bound that.
- The web app gets `yjs`, `@tiptap/y-tiptap` and Tiptap's collaboration
  extensions, all MIT.
- Undoing one change is as fine as a block, not as a keystroke, and
  refused where someone changed the block since.
- Anonymous sealed polls wait for a review we must commission.

## Alternatives

- **Operations ordered by the server instead of Yjs** (this ADR's
  second draft, on the wrong belief that Go had no Yjs): see the
  comparison under "Collaboration engine".
- **Yjs with the server storing updates it cannot read**, trusting a
  rendering each browser sends: search, exports and holds would rest
  on what a client claims.
- **A Node sidecar (Hocuspocus) or yjs in V8**: a second runtime
  beside the api, or inside it.
- **The channel document as sections in `memory`** (this ADR's first
  draft): a second kind of page beside the documents people ask for
  anyway.
- **Documents as files or as an assistant's workspace files**: no
  shared editing, no blocks bound to data.
- **Copying data into live blocks**: stale, and it would show a reader
  what the writer may read.
- **A `polls` module with its own schema**: its votes would need their
  own hold, export, erasure and retention, and the post would span two
  schemas.
- **Reactions as votes**: no single choice, no anonymity, no deadline.
- **Confirmation as the gate for automation** (the record until now):
  the document would always lag behind the channel by one person's
  click.
- **Upkeep on a scheduler of its own, or in observe mode**: a second
  engine, and an observer may only react and reply.
- **Handing old epochs' keys to a new member** for a document's
  history: ADR 0006 rules it out; a snapshot sealed anew is new
  content by a member.
- **Anonymous sealed polls by trusting the devices** to hide names: the
  server and every member could still read who sent which ballot.

