# 0038 Documents, the channel document and polls

## Status

Proposed. Nothing is built. It is decided together with ADR 0037
(workflows across channels) and ADR 0039 (assistant templates), which
use its words. The open questions are at the end.

## Context

A channel's state is spread over its messages. The record (decisions,
open questions, action items; `internal/modules/memory`) holds single
entries, but nothing says what the channel is for, which links matter
or what happened last week, and a new member reads back for an hour.
Longer shared texts (a postmortem, a report, a spec) are today a file
someone uploads or a message nobody else can edit. Teams also decide by
asking everyone, which is a message and a count of reactions: no single
choice, no deadline, no result. Polls were postponed as a plugin
(`BACKLOG.md`); there is no plugin runtime (ADR 0018).

Four principles hold for this ADR and for ADR 0037 and ADR 0039:

- **Automation acts.** An assistant or a workflow changes things
  directly where the effect is reversible, visible and attributed. A
  person's approval is for what cannot be undone or leaves Aiyori, and
  for channels whose owners ask for it.
- **Open by default** within what the acting person may do. Admins
  narrow; nobody has to widen first.
- **Limits are defaults** an admin sets, under ceilings the operator
  sets.
- **Releases.** 0.5.0 brings polls and documents that people,
  assistants and workflows edit. 0.6.0 brings automatic upkeep on the
  workflow engine. Nothing stands in for the engine in between.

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
| proposal | a change by automation in a channel set to `propose`: shown, not yet in effect, until a person accepts or rejects it |
| confirmation | a person's mark on an entry that it is right. It is optional and gates nothing, except in a channel set to `propose`, where accepting a proposal confirms it |
| approval | a named person's yes or no that lets a run or a workflow go on, for an effect that cannot be undone or leaves Aiyori (ADR 0037) |
| tool confirmation | the asker's yes to one tool call (ADR 0031) |

### Autonomy

- **A channel's autonomy** is a setting of the conversation in chat,
  which `memory`, `documents`, `assistant` and `workflows` read. With
  `act`, an entry or an edit by an assistant or a workflow is in effect
  at once. With `propose`, it is a proposal. The channel's owners
  choose; admins set the workspace's default and may hold every channel
  to `propose`.
  A workflow has the same setting of its own, and `propose` on either
  wins (ADR 0037).
- **What makes acting safe is the same everywhere**: the change is
  marked with its `by` ("by assistant Ann's helper", "by workflow
  Standup"), the place shows it (the document's and the record's
  history, the channel's event), the previous state is kept, and one
  action undoes it (`restoreDocumentVersion`, reverting or deleting the
  entry). Whoever may post in the channel edits or undoes it.
- **The record changes accordingly.** An entry by automation is a real
  entry with its `by`; `state` stays `proposed` only in a `propose`
  channel. `confirmedBy` becomes the optional mark above. An assistant
  reads entries with their `by` and whether a person confirmed them, as
  material. `propose_entries` keeps its name in the API and creates
  entries or proposals by the channel's setting.
- **Posting, notifying and reminding** inside Aiyori count as
  reversible and visible. Nothing in this ADR needs an approval; ADR
  0037 names the steps that do.

### Documents

- **A module `documents`** (schema `documents`, fragment
  `api/modules/documents.yaml`, switch `documents`): it owns data and
  can be switched off. It imports no feature module. `memory` keeps the
  record and nothing of documents.
- **A document belongs to one conversation** and is created by a
  message there, in the channel or a thread, which shows it as a card
  and opens it. Its permissions are the conversation's: who reads the
  conversation reads it, who may post edits it. People, assistants
  (tools `create_document`, `edit_document`), workflows (a step) and
  templates (a part) create one through the same operation.
- **Blocks.** A document is an ordered list of blocks with ids. A text
  block (heading, paragraph, list, table, code, quote, callout) holds
  Markdown as a message does: the same mention tokens, renderer and
  sanitizer. A mention in a block notifies as one in a message.
- **Live blocks are references, never copies.** `entries` (a channel's
  entries by kind and state), `poll` (a poll's question and results),
  `query` (a saved search) and, from 0.6.0, `recent`. The reader's
  client resolves a live block through the operation it names, with the
  reader's own rights; `getDocument` with `format=markdown` writes each
  as a link with that operation's name, for agents. So a document shows
  no one what they may not read, and nothing goes stale.
- **Editing is operations ordered by the server**, not a CRDT. An edit
  is a list of operations (insert, move, delete, replace a block) sent
  with the position it was made at
  (`applyDocumentOperations`); the server gives each the document's
  next position, as it does for messages (ADR 0032). Two people in
  different blocks never conflict. Two in the same block: the later
  one answers 409 with the block's new text, and the editor (Tiptap,
  already the composer's) replays its change on top. The editor shows
  who is in which block, through the same path as typing (ADR 0007).
  The API, assistants and workflows edit with the same operations.
- **Realtime.** `document.changed` with the document's id and position
  on the conversation's topic; clients fetch the operations after
  their position (`listDocumentChanges`). The browser never polls.
- **Versions.** The server writes a version when edits pause and every
  200 operations. `listDocumentVersions` names each with its time and
  the `by` of what changed since; `restoreDocumentVersion` writes the
  old content as new operations, so a restore is itself in the
  history.
- **Comments** are replies in the thread of the document's message,
  each naming a block. Mentions, notifications, search, retention and
  holds of comments are chat's, unchanged.
- **Proposals in a document.** In a `propose` channel, automation's
  operations are stored as a suggestion on their blocks, which a person
  who may post accepts or rejects.
- **Search.** Chat's search defines a narrow port for texts a
  conversation keeps outside messages; `documents` fills it with text
  blocks and titles, `memory` with entries. The search filters by the
  audience's conversations before it asks, and a hit links to the block.
- **Retention.** A document's operations and versions follow the
  conversation's period from when each was written. A document whose
  last change is older than the period goes as a whole, as its
  message does. The channel document is the exception below.
- **Legal holds and eDiscovery.** A hold that names the conversation
  keeps its documents with every version and operation; each removal
  takes the holds lock shared and asks in its transaction (ADR 0023).
  A new slot, `module.Held`, lets the holds module ask every module for
  what it keeps of a held conversation: `documents.jsonl` (versions as
  Markdown, operations with their `by`) and `record.jsonl` beside the
  messages, under the signed manifest. This closes the gap ADR 0023
  names for the record.
- **Personal data.** A person's export lists the documents they
  created and their operations (`documentChanges`); erasure drops the
  name and keeps the text, as for messages of a channel.
- **Not an assistant's workspace file** (ADR 0030): that stays a file
  of one conversation's sandbox. An assistant that wants people to edit
  its result creates a document.

### The channel document

- **Every channel has one**, created on first use with a default
  layout: Purpose (text), Decisions, Open questions and Action items
  (live `entries` blocks), Links and files (text) and, from 0.6.0,
  Recently (live `recent`). Owners change the layout like any document
  and may set another document of the channel in its place
  (`setChannelDocument`).
- **New members see it first**: a member with no read position in the
  channel opens it on the document. The server keeps no state for it.
- **Does its content expire?** A channel with a retention period of,
  say, 90 days deletes messages older than that. The question is
  whether the channel document's current text is such content. Two
  answers are possible: the current text of a section expires 90 days
  after it was last edited, like a message, so a purpose nobody touched
  disappears; or the current text stays while the channel exists and
  only its history (older versions and operations) expires after 90
  days. This ADR takes the second: the document is the channel's
  description, like its name and topic, which retention does not
  touch, and a page that empties itself helps no new member. A person
  who writes into it what must expire removes it there, and the removed
  text then expires with the history.

### Upkeep (0.6.0)

- **A built-in workflow** (ADR 0037): the trigger `quiet` and one
  assistant step of the run kind `upkeep`. `documents` and `memory`
  build no scheduler, and 0.5.0 has no automatic upkeep.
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
  `internal/chat/polls`, not a module: it is posted in the message's
  transaction and its votes are kept, exported, erased and held as a
  form's answers are, with no new removal path.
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
  `Message.interaction.poll` adds the options with their counts, the
  number of voters and the caller's own choice. Results are live
  (`interaction.answered`, clients refetch); an anonymous poll shows
  counts from three ballots on and at closing, so the first votes name
  nobody.
- **A changed vote** replaces the earlier one. On a message a legal
  hold covers, each replaced vote leaves the chat for the hold with
  its time, as a reaction taken back does (ADR 0023): the hold has the
  whole sequence, the chat the current vote.
- **Anonymous.** The poll stores that a person voted, and the choice
  apart from it. For a `final` vote nothing links the two. For a
  `changeable` one the choice is filed under a key derived from the
  person and a secret of the poll, which is deleted when the poll
  closes; until then someone with the database could link them, and
  the poll says so. The sender, admins, the API, a person's export and
  a hold's export never see who chose what.
- **Closing.** The sender or a channel owner closes a poll; the api's
  poll round closes it at `closesAt`. At `remindAt` the round notifies,
  once, those who may vote and have not, by each person's notification
  settings; not in a large conversation (ADR 0032).
- **Outcome.** Closing writes the event `poll.closed` with the
  message's id. With `recordsDecision` (default on), `memory` hears it
  and adds a decision with `by` "poll": the question, the option with
  the most votes, the counts, linked to the poll. A tie or no vote adds
  nothing. In a `propose` channel it is a proposal. This works with
  assistants and workflows switched off.
- **In a workflow** (ADR 0037) the step `poll` posts a message with
  `poll` and waits for `poll.closed`; the trigger `poll` starts on it.
  The engine counts nothing itself. A question with free answers (a
  standup's) is the step `ask` with a form; a poll is for a choice.
- **Where people start one.** The composer's "+" opens a dialog
  (chat's feature, folder `polls`); `/poll Question | A | B` is a
  built-in command run on the server with the defaults; the API and
  MCP through `postMessage`. Assistants get the tool `create_poll`
  where they may post; it follows ADR 0031 as posting a message does.
- **Accessibility and phone.** Options are a radio or checkbox group in
  a `fieldset` named by the question; each result is text ("3 of 7
  votes, 43 %") beside its bar; a count that changes is announced
  politely; the dialog and the poll use the design system's components
  and stack at phone width.

### End-to-end encrypted channels

The server cannot read these (ADR 0006), so each feature is done by the
members' devices, with the server ordering and bounding ciphertext.

**Documents, sealed.**

- Every operation is an MLS application message of the channel's group,
  sealed by the editing device; the title is a block. The server stores
  it with the document's id in clear and gives it the next position,
  only in the current epoch, as for sealed messages. Devices apply
  operations in that order, which is why ordered operations serve here
  as well as a CRDT would, with one model for both kinds of channel.
- **History across epochs.** A member added in epoch N cannot open
  operations sealed before it. So at each epoch change the server marks
  the channel's documents as waiting, and the first device of a member
  that holds a document's state seals a snapshot of it in the new
  epoch. The server takes one snapshot per document and epoch, with the
  position it covers. A new member starts from it; what was before
  stays closed to them, as messages do ("from when you joined"). The
  other members' devices compare the snapshot with their own state and
  warn the channel when they differ, since its author is a member who
  could have changed it. A person's own new device reads history from
  their key backup, as for messages.
- Retention deletes sealed operations a snapshot covers once they are
  older than the period. A hold keeps them and the export contains them
  as ciphertext. Search over them is the device's local index.
- Live blocks: `poll` works, tallied on the device. `entries`, `query`
  and `recent` need the server's reading and show that they are not
  available here, unless an assistant was admitted.

**An admitted assistant.**

- Members may admit an assistant into an encrypted channel as an MLS
  member: an owner's device adds the assistant's device by a commit,
  as it adds a person's. The assistant's device key lives in the work
  role, which runs it with ts-mls in its sandbox worker, the library
  the browsers use; the server's own code still parses no MLS.
- **It is explicit and visible.** Admitting shows what changes: from
  this epoch on, the work role of this server and the assistant's model
  provider read what is written here; earlier epochs stay closed to
  it. The channel carries a mark while the assistant is a member, a
  system message names who admitted and who removed it, and removing
  it is a commit like removing a person. Admins may forbid admitting.
- With it, mentions and upkeep work as elsewhere, and the assistant
  writes sealed operations and messages as a member. The record and
  search stay off: they are the api's, which has no key.
- This changes ADR 0006's promise for the channels that admit one. Its
  threat model gets that case when this phase is built.

**Polls, sealed.**

- Question and options are sealed in the poll's message. In clear the
  server gets only the poll's id, its modes and `closesAt`.
- **Open ballots.** A ballot is a sealed message that names the poll
  in clear. The server takes one ballot per member (a later one
  replaces it where votes are changeable; a hold keeps the replaced
  ciphertexts) and none after `closesAt`. Devices tally. The server
  learns who voted and when, never what.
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
  third's vote: counts show from three ballots on, as above.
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
  WebCrypto. Both follow the RFC's test vectors; neither has a
  published audit we know of, like ts-mls. The anonymous sealed poll
  therefore ships only after an outside review of this protocol.

**Phases.**

| Release | Encrypted channels get |
|---|---|
| 0.5.0 | sealed polls with open ballots, changeable or final |
| 0.6.0 | sealed documents with snapshots per epoch |
| after the review | anonymous sealed polls; an admitted assistant and upkeep through it |

Until its phase a feature shows in an encrypted channel when it comes,
not that it is missing for good.

### Limits

Each is a default an admin changes (`setDocumentPolicy`, chat's
workspace settings), up to a ceiling from the operator's
configuration.

| Limit | Default | Ceiling |
|---|---|---|
| options of a poll | 20 | 20 (the form's catalog) |
| documents per conversation | 200 | `DOCUMENTS_MAX_PER_CONVERSATION` |
| blocks per document, size of a text block | 2,000, 16 KiB | `DOCUMENTS_MAX_BLOCKS`, `DOCUMENTS_MAX_BLOCK_BYTES` |
| operations per person and minute | 600 | `DOCUMENTS_MAX_OPERATIONS_PER_MINUTE` |

The policy also narrows who creates documents and polls (default:
whoever may post) and the default autonomy.

### API, compatibility and rollback

Every function is an operation, usable with an API key and through MCP
`call_api`; the MCP task tools `create_document`, `edit_document` and
`create_poll` are the assistants' tools declared once. Tag `documents`
with the scopes `documents:read` and `documents:write`, within a key's
channels.

All of it is additive (ADR 0033). Migrations expand only: a new schema
`documents`, new columns and tables in `chat` and `memory`. Rolled back
to 0.4, the api ignores them: a poll shows as a form whose votes are
kept and counted again by 0.5; documents are not served and lose
nothing; an entry by automation shows as confirmed.

## Phases

1. **0.5.0, polls**: the part in chat, all four modes, the dialog,
   `/poll`, `create_poll`, the decision on closing, sealed polls with
   open ballots.
2. **0.5.0, documents**: the module, operations and versions,
   comments, live blocks, the channel document, autonomy and the
   record's `by`, search, retention, `module.Held`.
3. **0.6.0**: upkeep on the workflow engine with `recent`; sealed
   documents.
4. **After the review**: anonymous sealed polls; an admitted assistant.

## Consequences

- `BACKLOG.md` and the product page lose polls from what is postponed.
- The record's confirmation is no gate any more. What an assistant
  wrote counts until someone undoes it, so the `by` mark, the history
  and the undo carry the trust the gate carried.
- `module.Held`, the search port and the channel's autonomy are new
  parts of the core, which ADR 0037 and ADR 0039 use too.
- Two people typing in one paragraph take turns instead of merging
  letter by letter.
- An encrypted channel that admits an assistant is readable by the
  work role from then on. That is the members' choice, shown in the
  channel.
- Anonymous sealed polls wait for a review we must commission.

## Alternatives

- **A CRDT (Yjs) for documents.** Tiptap supports it and it merges
  typing in one paragraph. But the server is Go, and we know of no
  maintained Go implementation of Yjs: the api could neither
  search, export, hold nor let an assistant or the API edit a document
  without a second runtime, or it would trust a snapshot each browser
  claims. A CRDT's gain is merging without a server that orders, and
  Aiyori always has one, for ciphertext too.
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
- **An MLS library in the api for the admitted assistant**: ADR 0006
  keeps MLS out of the server's own code.
- **Anonymous sealed polls by trusting the devices** to hide names: the
  server and every member could still read who sent which ballot.

## Open questions

Each with the recommendation.

1. **Ordered operations or Yjs?** Ordered operations, for the reasons
   under Alternatives. The price is turn-taking inside one paragraph.
2. **Does the channel document's current text outlive the retention
   period?** Yes; only its history expires (see "Does its content
   expire?").
3. **Where does a channel's autonomy live?** In chat's conversation
   settings, since four modules read it; ADR 0037 and ADR 0039 name the
   same setting.
4. **Is `changeable` the default for votes?** Yes; a sender who wants a
   binding vote chooses `final`.
5. **May the key of a changeable anonymous vote exist until closing?**
   Yes, said in the poll; who needs more chooses `final`.
6. **Who reviews the anonymous sealed poll, and when?** An outside
   review before phase 4, together with the admitted assistant's change
   of ADR 0006.
7. **May owners admit an assistant into an encrypted channel without
   every member's yes?** Owners admit, every member is told and the
   channel is marked; a member who disagrees leaves. A vote of all
   members would be a sealed poll and can come with phase 4.
