# Record, documents and polls

The decision is [ADR 0038](../adr/0038-documents.md) for documents and [ADR 0037](../adr/0037-workflows.md) for autonomy; this page holds how it works and why.

A channel's state is spread over its messages. The record (decisions,
open questions, action items; `internal/modules/memory`) holds single
entries, but nothing says what the channel is for, which links matter
or what happened last week, and a new member reads back for an hour.
Longer shared texts (a postmortem, a report, a spec) are today a file
someone uploads or a message nobody else can edit. Teams also decide by
asking everyone, which is a message and a count of reactions: no single
choice, no deadline, no result. Polls were postponed as a plugin;
there is no plugin runtime (ADR 0018).

Four principles hold for the record, documents and polls, for workflows (ADR 0037) and for templates ([Templates](../explanation/templates.md)):

- **Automation acts.** An assistant or a workflow changes things
  directly where the effect is reversible, visible and attributed. A
  person's approval is for what cannot be undone or leaves Aiyori, and
  for channels whose owners ask for it.
- **Open by default** within what the acting person may do. Admins
  narrow; nobody has to widen first.
- **Limits are defaults** an admin sets, under ceilings the operator
  sets.
- **One engine.** The upkeep of documents runs on the workflow engine;
  nothing stands in for it.

Polls, the record and its autonomy are built, and documents people and
automation write together, sealed in end-to-end encrypted channels, with
versions, comments, live blocks and a document for each channel, which a
channel's upkeep keeps up to date;
[data sets](../explanation/data-sets.md) bring numbers from outside
into a document.

## Words

| Word | Means |
|---|---|
| record | a channel's entries (`memory`) |
| entry | one thing the record keeps: a `decision`, a `question` (open until answered) or an `actionItem` (owner, due date, open until done) |
| document | a page of blocks that belongs to a conversation |
| channel document | the one document a channel shows first; every channel the server reads has one |
| block | one part of a document: text, or a live block that shows data kept elsewhere |
| step | one change of a document as the editor makes it: text replaced, a mark set, an attribute changed (ProseMirror's step) |
| commit | the steps a sender sends together. The server gives each its place in the document's order, the document's version |
| section | a heading block and the blocks under it, up to the next heading of its level |
| by | who made a change: a person, or an assistant or workflow, named with its run. Every change of an entry or a document carries it |
| autonomy | a channel's setting for automation: `act` (default) or `propose` |
| proposal | a change by automation in a channel set to `propose`, or from foreign input (see Autonomy): shown, not yet in effect, until a person accepts or rejects it |
| confirmation | a person's mark on an entry that it is right (`state: confirmed`). Only a person gives it. An entry by automation in a channel set to `act` is in effect without it, unless it is from foreign input (see Autonomy); a proposal is confirmed by accepting it |
| approval | a named person's yes or no that lets a run or a workflow go on, for an effect that cannot be undone or leaves Aiyori (ADR 0037) |
| tool confirmation | the asker's yes to one tool call ([Trust rules](../explanation/trust-rules.md)) |

## Autonomy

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
  `create_document`, `open_channel_document` and `edit_document` change only the conversation's
  record and documents, marked, shown and undone as above. Under [Trust rules](../explanation/trust-rules.md) they are reversible writes inside the conversation: they ask
  nobody, follow the channel's autonomy instead of trust rules, and run
  in unattended runs (a task, upkeep, a workflow's `agent` step).
- **Foreign input does not act unseen.** In an `act` channel, an entry
  or a document edit by automation becomes a proposal when it carries a
  URL or a mention that appears only in text no person who may post in
  the channel wrote. The comparison is against the material of the run
  that wrote it: the trigger's payload, the messages it read, tool
  results, files and relayed text. A URL or mention is foreign when it
  appears there only in text no such person wrote (a webhook's body or
  message, a message relayed from a shared channel, a file, a tool
  result, an assistant's own earlier output, the words a message only
  quotes, what a workflow posted as a person). URLs are compared after
  normalising: scheme and host in lower case, without fragment and
  trailing slash. An action item's owner that automation chose counts
  as a mention. This holds for entries from 0.5.0 (a `record` step,
  `propose_entries`) and for documents from 0.6.0. What a document
  shows already is not foreign to it, a link in it counts as its whole
  address, a run that works for nobody who may
  post suggests, and a run whose answer is held for the asker writes
  nothing others read. The proposal names
  where the URL or mention came from only as far as every reader of the
  channel may see it: a message of the channel by its id, anything else
  (another channel's message or file the run reached through the asking
  person's access, a tool or connector result, a trigger's value, a
  workflow's step) by its kind alone, since its name or id would tell the
  channel's readers of what they cannot open. Text written by
  automation keeps a visible mark ("by assistant Ann's helper") in the
  rendered document until a person edits it.
- **Posting, notifying and reminding** inside Aiyori count as
  reversible and visible. Nothing on this page needs an approval; ADR
  0037 names the steps that do.

## Documents

- **A module `documents`** (its schema, contract fragment and kill switch
  have its name): it owns data and
  can be switched off. It imports no feature module. `memory` keeps the
  record and nothing of documents.
- **A document belongs to one conversation** and is created by a
  message there, never a reply (its comments are the message's own
  thread), which shows it as a card and opens it. Its permissions are the conversation's: who reads the
  conversation reads it, who may post edits it. People, assistants
  (tools `create_document`, `open_channel_document`, `edit_document`; asked in
  a direct conversation also `create_document_in_channel`), workflows (a step) and
  templates (a part) create one through the same operation.
- **Content.** A document is the tree Tiptap edits, kept as its JSON:
  blocks (heading, paragraph, list, table, code, quote, callout) with
  text, marks and the same mentions as a message. One schema file says
  which nodes and marks exist and how they nest; the web app's editor
  and the server both use it, and a test holds the editor to it. What
  the schema does not know is refused, and so is an attribute's value
  outside what it allows: a link that is not `http`, `https` or
  `mailto`, a live block's parameters its module does not take. For the API, search, exports and
  assistants the server writes the tree as Markdown. A mention in a
  block notifies as one in a message.
- **Live blocks are references, never copies**, and **each module
  brings its own**: a block names an operation and its parameters, and
  `documents` knows no more of it. The module that owns the data
  gives the block's kind, its parameters' schema and, in its web
  feature, the component that shows it (a slot, ADR 0018), so a new
  module adds blocks without a change to documents. From 0.6.0:
  `entries` (memory: a channel's entries by kind and state), `poll`
  (chat: a poll's question and results), `query` (chat: a
  `searchWorkspace` call whose parameters the block stores), `recent`
  (workflows: the digest its upkeep run wrote, `getChannelDigest`) and
  `data` (a data set). The reader's client
  resolves a live block through the operation it names, with the
  reader's own rights; `getDocument` with `format=markdown` writes
  each as a link with that operation's name, for agents. So a document
  shows no one what they may not read, and nothing goes stale. A block
  whose module is switched off says so.
- **People write together, the server orders** ("Writing together"
  below). The editor is Tiptap, already the composer's. Everyone's own
  typing shows at once; what others changed meanwhile moves it to its
  new place. Edits made offline are kept on the device, also over a
  reload, and go out when it is back.
- **The server holds the document.** It stores every commit with who
  sent it and when, applies it to its own copy, and so searches,
  exports and holds documents and lets the API, assistants and
  workflows edit them: an `editDocumentBlocks` call names blocks and
  Markdown, and the server makes the change a commit of its own, with
  its `by`. A block's name stands for what it reads, so a call made
  on a text that changed meanwhile finds its block or is refused
  (`document-blocks-changed`). Automation edits this way alone: its steps
  would carry neither mark nor suggestion. A commit's `by` is the sender the server authenticated.
- **Realtime.** A client sends its steps with `sendDocumentCommit`,
  naming the version it made them on and an id of its own, so one sent
  again after a lost answer counts once. `document.changed` with the
  document's id and version goes to the conversation's topic, and
  clients fetch the commits after theirs (`listDocumentCommits`). The
  browser never polls and the event carries no content. Who is in a
  document and where their cursor is goes the way typing does, outside
  the outbox (ADR 0007).
- **Versions a person sees.** The server keeps the whole state when
  edits pause and every 200 commits or 2 MiB of changes, never one equal to the last, and tells modules so once
  (`document.saved`; `document.changed` is for screens alone), with the
  highest run depth of the commits in it. `listDocumentVersions` names each
  with its time and the `by` of what changed since.
  `restoreDocumentVersion` writes the old content as a new commit, so a
  restore is itself in the history. Undoing one change of an assistant
  or a workflow (`undoDocumentEdit`) puts the blocks it touched back as they
  were: the server keeps them with the edit, for a document's newest 100
  edits and 2 MiB of them, until nothing of what one wrote is left. When someone else changed
  one of those blocks since, the undo is refused and names the blocks; the
  person then restores a version or edits by hand.
- **Comments** are replies in the thread of the document's message,
  each anchored to a range of the document. The server moves the range
  with every commit, so it stays on its words while people edit around
  it and turn the paragraph into a heading or a list; when its words are
  deleted, the comment stays in the thread and says so. Mentions,
  notifications, search and holds of comments are chat's; their
  retention is the document's (below).
- **Proposals in a document.** A proposal is stored as the
  blocks it puts there and where, not as steps, since the
  text it was made on changes until someone decides; its place moves with
  the text as a comment's does. The editor shows
  the proposal as a suggestion, and it waits in `listProposals` (kind
  `documentEdit`). A person who may post accepts it, and
  only then the server writes the commit against the current state, with
  the automation's `by` and the person who accepted. What is accepted is
  what was shown: the acceptance names the `digest` of the text the
  proposal takes away and puts there, and when someone changed that text
  since, or deleted it, it is refused, says which blocks, and the person
  looks at it again. Text beside it may change. A rejected proposal keeps
  its id alone, so that a run that sends it again does not bring it back.
  A document holds 20 at most, and takes none once those have 2 MiB.
- **Search.** Chat's search has a narrow port for texts a conversation
  keeps outside messages (`search.Texts`, the slot `Provides.Texts` and
  `Work.Texts`): `documents` fills it with text blocks and titles,
  `memory` with the entries in effect. The search reads which
  conversations its audience reads before it asks a source for those
  alone, and checks each hit's conversation and message again. An API key
  needs `channel-documents:read` or `memory:read`, also when it asked an
  assistant; an agent that is no member finds documents only by a grant
  that takes them in. The hits are the `texts` of `searchMessages` and
  `searchWorkspace`, at most ten beside the first page of messages; they
  are found by words, not by meaning, and not under a filter only a
  message can pass (`from:`, `has:file`, `is:thread`). A document is one
  hit: the block with the most of the words, which the link opens. A round
  writes the words and block texts of changed documents every 15 seconds
  (`documents.words`), so a search reads the text of no document whose index
  is current. Of those changed since, it takes the three best by their index
  and looks at their text as it is now; others wait for the round. One of up
  to 128 KiB is searched anew. Of a larger one only the block that matched is
  looked for: it is shown while it still stands there, or its changed text
  still has as many of the words. So a hit never shows deleted text, but for
  up to a round a large document may be found by several words of which one,
  in another block, is gone. A document that cannot be read or indexed is
  logged and left out alone, and the round takes it after all others. A source
  that fails or is late (`SEARCH_TIMEOUT`) is left out, never the messages.
- **Retention.** Versions follow the conversation's period from when each
  was written; the newest stays until the next is kept, since its text is
  the current one. Automation's edits, with the text they replaced, and the
  suggestions that wait go by when they were made. Commits go after 90 days, or after that period where it is
  shorter: the versions are the history, commits only bring devices up to
  date. The current state, which holds none of the text deleted since,
  stays. A legal hold keeps them all, also the text of a suggestion
  rejected meanwhile and an edit that was undone, written over or made way
  for newer ones, which only the hold's export shows; both go with the next
  round once no hold covers the document. The document's
  message and its comment thread are kept while the document lives. A
  document whose last change is older than the period goes as a whole,
  with its message and thread. The channel document is the exception
  below (ADR 0016).
- **Deleting.** While a document lives, deleting its message is
  refused (409). `deleteDocument` removes the document with its message
  and thread, under the holds lock ([Legal holds and eDiscovery](../explanation/legal-holds.md)),
  and is refused (409) while a hold covers the document; the answer says
  that it has to be kept, not why. The channel document
  cannot be deleted, only replaced with `setChannelDocument`. Only the
  document's creator, the channel's owners and admins delete one; no
  assistant tool or workflow step deletes a document.
- **Legal holds and eDiscovery** follow [Legal holds and eDiscovery](../explanation/legal-holds.md): a held document is
  kept with every version and commit, each removal takes the holds lock
  shared and asks in its transaction, and `documents` answers the slot
  `module.Held` with `documents-NNNNN.jsonl`, as `memory` does with
  `record.jsonl`. A hold covers a document by its conversation, by a
  custodian who created it or wrote in it, and by a message of its thread.
  Every removal locks the document before the holds and its messages.
- **Personal data.** A person's export lists the documents they
  created, the commits they sent (`documentChanges`), the kept versions
  they wrote in (`documentVersions`) and automation's edits they asked for
  or accepted (`documentEdits`, without the text); their comments are among their
  messages. Erasure drops the name and keeps the text, as for messages of
  a channel; a held document keeps the name until the hold is released. A
  demo visitor's documents go with their messages and channels.
- **What automation wrote** keeps its visible mark as ranges the server
  stores beside the text and moves like a comment's. It sets them when an
  assistant or a workflow writes (`listDocumentEdits`); a block a person
  changes loses its mark.
  They are no part of the document, so no commit can forge or remove one.
- **Not an assistant's workspace file** ([Agent tools and sandbox](../explanation/agent-tools.md#the-workspace)): that stays a file
  of one conversation's sandbox. An assistant that wants people to edit
  its result creates a document.

## Writing together

**The way.** Tiptap stands on ProseMirror, which has a way of its own to
write together: changes are steps, and one authority puts them in order.
Aiyori's server is that authority. It takes a commit made on an older
version, moves its steps over the commits since, applies what still fits
and stores it as the next version. A browser that receives a commit
moves its own unsent steps over it by the same rule, so everyone ends
with the same document. A step that no longer fits (someone deleted the
paragraph it was in) is dropped by everyone alike.

**Why not Yjs**: both ran in the same trial on 2026-12-23, with the web app's editor in Chromium and WebKit against
a server in Go.

| | ProseMirror's steps, ordered | Yjs |
|---|---|---|
| Server in Go against the original in JavaScript | equal in 3,000 random histories (165,000 commits) with [prosemirror-go](https://github.com/zweiundeins/prosemirror-go) | equal in 12,000 with [Deln0r/ygo](https://github.com/Deln0r/ygo); [reearth/ygo](https://github.com/reearth/ygo) differed in 6 and placed 78 of 300 anchors wrongly |
| Several people type at the very same caret position | their words can mix, up to a third of them on a bad connection; no letter is lost | words stay whole, but for 2 in 1 of 14 runs |
| A person joins a paragraph with the line above while another types in it | nothing lost | letters lost in 6 of 6 tries: the binding deletes the paragraph and writes it anew |
| A commented paragraph becomes a heading or a list | the server moves the range | the anchor is lost, for the same reason |
| Undo beside others, long offline work, lost answers | pass | pass |
| The costliest hostile update found, about 256 KiB | 2.7 s, and it can be stopped between two steps | 84 s (reearth 6 s), and nothing stops it inside |
| What the server stores | the document's JSON | Yjs's binary format |
| Size of the Go code | 8,000 lines, no dependency | 49,000 lines, one dependency |

Words that mix are seen and put right at once; letters and comments that
vanish are not. Yjs would be the better choice without a server, which
Aiyori always has.

**The rules that hold it.**

- **One rule moves steps, on both sides.** Go's `Rebase` and the
  browser's must agree on every commit. The cross-test runs the web app's
  real editor schema and random histories through both and compares the
  documents and the steps kept; it runs in `make test` with the damaged
  and hostile inputs of the trial.
- **The browser never rests on undoing its own steps.** The usual plugin
  takes them back, applies the others' and puts them on again; in heavy
  editing that failed in 16 of 6,000 simulated sessions, stuck or with
  another text, since taking a step back does not always restore what
  was there. So the web app keeps the document as the server confirmed
  it beside the one on screen, works out each commit's result from it,
  and corrects the screen where the two differ. Sent steps are known by
  their commit's id, never by their number. No session of 24,000 failed.
  The part is ours, in the web feature `documents`, after the MIT-licensed
  `@stepwisehq/prosemirror-collab-commit`.
- **The package sits behind a port.** `documents` defines what it needs
  (read and check a tree, move and apply steps, move a range, write
  Markdown) and one adapter fills it. prosemirror-go is young and rests
  on one person; it is MIT, small and pinned, a new version is a
  reviewed diff, and Aiyori can keep it alone.
- **Applying is bounded** ("Limits"). A commit is limited in bytes, steps
  and depth before it is applied, a document in size and blocks after it,
  and the time limit is checked between two steps. A commit that is
  large or took long counts as several against its sender's rate. A commit that fails
  is refused as a whole and the stored document untouched; the browser
  then stops sending, says why, keeps the text on screen and on the
  device, and offers it to be copied. Running out of time while moving an older commit is no such
  failure: it is answered as one too far behind (next point). Restoring a version or replacing the text is one step,
  whatever its size.
- **The one behind catches up.** A commit may be made at most 1,000
  versions and 2 MiB of steps back. A device further behind, or whose commit takes too long
  to move (409 `behind`), fetches the commits, moves its own steps over them itself, as it does for every
  commit it receives, and sends again.
- **How long a device may be away**: as long as the server keeps commits,
  90 days, or the conversation's retention period where that is shorter. A
  device that comes back later is told so and offers to save its text as a
  new document of the conversation, or to copy it, before it loads the
  current one; nothing is thrown away unasked. The new document has each
  mention as plain text, so nobody the old one mentioned is notified
  again; like a name someone typed, it stays when the account is erased.
  The mention of an account or group that is gone stays a mention. While
  the names cannot be read, nothing is saved and the page says so.
- **The schema has a number**, which `getDocument` answers and every
  commit names. A node or mark is only ever added, only in a new minor,
  and raises it; that release marks it as a break of the API (ADR 0033),
  since a program that sends commits has to follow. A client with a lower number than the server's (an open
  tab, an installed app, an API client) may read Markdown but gets 409
  `outdated` for a commit, and the web app asks to reload. A server rolled
  back to the release before answers a document with nodes it does not know
  with 409 `newer` and leaves it as it is, and so a commit that names a
  higher number than its own.

## The channel document

- **Every channel the server reads has one** (a direct conversation and
  an end-to-end encrypted channel have none), created on first use with a
  default layout: Purpose (text), Decisions, Open questions and Action items
  (live `entries` blocks), Links and files (text) and Recently (live
  `recent`). Its message is an ordinary card message,
  so people comment in its thread; a system message could not be
  replied to ([System messages](../explanation/system-messages.md)). The message is posted with the document, in
  the name of the person who first opens it, whose action created it: one
  who may create documents there. The headings are in the workspace's
  language, and a section whose live block no module brings is left out.
  Owners change the layout like any document and may set another
  document of the channel in its place (`setChannelDocument`).
- **New members see it first**: a member who has marked nothing read in
  the channel since they joined (`firstLook` of getChannel) opens it on
  the document, if someone created one by then. Members from before
  channels had one stay where they are.
- **Does its content expire?** A channel with a retention period of,
  say, 90 days deletes messages older than that. The question is
  whether the channel document's current text is such content. Two
  answers are possible: the current text of a section expires 90 days
  after it was last edited, like a message, so a purpose nobody touched
  disappears; or the current text stays while the channel exists and
  only its history (older versions and commits) expires after 90
  days. Aiyori takes the second: the document is the channel's
  description, like its name and topic, which retention does not
  touch, and a page that empties itself helps no new member. A person
  who writes into it what must expire removes it there, and the removed
  text then expires with the history. Its message and comment thread
  stay with it. `setChannelDocument` moves this exception to the new
  channel document; the replaced one follows the period again, counted
  from then.

## Upkeep

- **A built-in workflow** (ADR 0037): the trigger `quiet` and one
  `agent` step of the run kind `upkeep`. The engine runs it through
  the assistant module (`module.Upkeep`) under the step's id;
  `documents` and `memory` build no scheduler.
- **The run** reads the messages since the workflow's last run that
  succeeded (at most the last 7 days), the channel document and the
  record, as material. It adds entries (`propose_entries`), closes open
  questions and action items that are done (`close_entries`), edits the
  document's text blocks (`edit_document`) and writes the digest the
  `recent` block shows. It has no other tool: it posts, reacts and asks
  nobody. A channel without a document gets one, whose message says so,
  once the run may start (its payer and its rights were checked); where
  automation only proposes, or the workflow's owner may not post, the
  run does without. By the channel's autonomy its changes are in effect or
  proposals; a closing has no proposal, so where the channel lets
  automation only propose, the run closes nothing. A closed entry names
  the assistant, and a person reopens it. The digest is never a proposal: it is
  marked as written by the assistant, replaced by each run and read by
  no assistant as fact. It is kept among the assistant's summaries, so
  it goes when a message it was written from is changed, deleted or
  expires; one a legal hold keeps after that is shown to nobody. An API
  key reads it with `workflow:read` and `chat:read`.
- **Debounced with a guaranteed latest start.** The `quiet` trigger
  fires once the channel was quiet after new messages of people, and at
  the latest a set time after the first of them, however busy the
  channel is (ADR 0037).
- **Its switch and thresholds are the workflow's.** The channel's
  owners switch upkeep on, choose the assistant that keeps the document
  (a member of the channel) and set `quietMinutes`, `minMessages` and `maxWaitMinutes` on the
  built-in workflow in the channel's list of workflows, where its run
  history and cost are shown too (ADR 0037). `documents` and `memory`
  have no setting or operation for it, and its runs count against the
  workflows' bounds.
- **The channel side pays** (`billing.ResolvePayer`, as observe mode).
  At a cap or a billing refusal it pauses and says why.

## Polls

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
  ([Legal holds and eDiscovery](../explanation/legal-holds.md)): the hold has the whole sequence, the chat the current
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
  form. It follows [Trust rules](../explanation/trust-rules.md) as posting a message does.
- **Accessibility and phone.** Options are a radio or checkbox group in
  a `fieldset` named by the question; each result is text ("3 of 7
  votes, 43 %") beside its bar; a count that changes is announced
  politely; the dialog and the poll use the design system's components
  and stack at phone width.

## End-to-end encrypted channels

The server cannot read these (ADR 0006), so each feature is done by the
members' devices, with the server storing and bounding ciphertext.

**Documents, sealed.**

- **How a commit is sealed.** As a ballot is ("Polls, sealed"), not as an
  MLS application message: those share the sender's message ratchet, so a
  member who reads the chat and not the document would soon fail to open
  that sender's next message. A commit is sealed with AES-256-GCM under
  the epoch's MLS-Exporter("aiyori document") secret and signed by the
  sender's leaf. The channel, the group's generation, the epoch, the
  document, the version it was made on, its ref and the schema number are
  authenticated with it, so the server cannot show it in another place; a
  device refuses one that does not match. A device keeps the secret as long as a ballot's.
  The title is part of the content.
- **What a device checks before it applies one**, as for a ballot ("What a
  device counts"): the signature is that of the leaf it names in that
  epoch, the leaf's credential names the sender the server lists, that
  device was trusted then, and the epoch is not older than that of the
  version before. What someone sealed before they left the channel stays,
  also where a device reads it later; the cost is said in
  [End-to-end encryption](encryption.md), "Trust".
- **Everyone has the same document, or sees that they do not.** Each
  commit also authenticates the hash of what came right before it (the
  ciphertext of a commit or a snapshot), and holds, inside its ciphertext,
  the hash of the document it was made on: in clear that one would let the
  server test guesses of the text. A
  server that showed two halves of the members different commits as the
  same version is found out at the next commit that reaches the other
  half: the hashes differ, the device applies nothing, stops sending, says
  that the document has split and asks for a new snapshot ("Settling").
- **Which entry may change what.** An entry is *vouched for* when a device
  trusted in its epoch signed it for this document, version, ref and kind,
  and that device's person is the one the server lists as its sender. All a device does follows
  from this table; what it says of a stop is worked out anew from what it
  holds and what is listed, so nothing the server withdraws leaves a
  trace.

  | Entry | The text held | Where the device goes on | What it keeps |
  |---|---|---|---|
  | not vouched for: no signature that fits, a leaf that only names a member's device (its key is not the one certified), another account than the signer's, another place, or an epoch earlier than the entry held | stays; the device stops, and answers with its own text | leads nowhere: what follows it alone is not followed | nothing |
  | of a later epoch this device was not in, so it cannot tell who signed it | stays; it stops and waits for a snapshot it can check | leads nowhere | nothing |
  | signed, by a device not trusted (its person's identity key changed) | stays; it stops, until the person trusts it. Once its person is no longer in the channel, or somebody starts anew, the device answers with its own text and everyone goes on after the entry | leads nowhere | nothing |
  | signed, in a newer schema | stays; it stops and asks to reload | leads nowhere | nothing |
  | vouched, does not follow the entry held (after a split), or is of an earlier epoch | stays; it stops | leads nowhere | nothing |
  | commit on this device's text | its steps, or none where it breaks a rule | from there | the text |
  | commit on another text | stays; it stops | leads on, but a later snapshot must equal the text held | nothing |
  | entry the device has no secret for any more | stays; it stops | leads on; where all from the entry held on are such, the next snapshot is taken without comparing | nothing |
  | snapshot of an equal text | stays | from there; a split seen from here ends | the text, and a version |
  | snapshot of another text | stays; it stops and objects | leads on, as a commit on another text | nothing |
  | snapshot taken without comparing | the snapshot's, and the person is told whose word it rests on | from there | the text, and a version |
  | settling whose text is found | the text it names | from there; every split it comes after ends | the text |
  | settling whose text is not found | stays; it stops | leads on, as a commit on another text | nothing |
  | settling not vouched for | stays; it stops | leads nowhere, and the snapshot before it takes no more objections: the device answers with a snapshot of its own | nothing |
  | objection | stays | makes no version; a text to choose where it is vouched for and holds one, else only shown | nothing |

  Two windows of one device share the text it keeps. A window replaces it
  only where it took the entry that text is of, or a settling that comes
  after that entry, by the links of entries that are vouched for. Otherwise
  it was shown another line: it takes nothing in until members choose a
  text or the person starts anew. A snapshot does not do, even one that
  comes after both: it was compared with this window's text alone.
- **The server orders.** It stores ciphertext with the document's id and
  version in clear, only in the current epoch, and bounds its size and
  rate; it applies nothing. It refuses an entry whose clear part names
  another kind, document, version, ref, schema, epoch or generation of the
  group than the request: the devices would all stop at it, so one member
  could end the document for everyone. It cannot move steps it cannot read, so it
  takes a commit only on the newest version and refuses another (409); the
  device then moves its steps itself, seals them anew and sends again. The
  trial ran this way too: typing, undo and offline work passed.
- **Devices hold a commit to the same rules**, since the server cannot: the
  schema with its values, and the limits on steps, depth, blocks and size.
  Here these are the defaults below, whatever the admins set, and only a
  new schema number changes them, so every device decides alike. The
  number is also in clear: the server refuses a commit above or below its
  own, and a device below a commit's number stops and asks to reload,
  rather than drop what it does not know. One that breaks a rule
  is dropped as a whole by everyone and named with its sender; it keeps its
  version, the next commit follows it in the chain, and the document's hash
  stays as it was. No time
  limit applies there: devices would decide differently.
- **History across epochs.** A member added in epoch N cannot open
  commits sealed before it. So at each epoch change the server marks
  the channel's documents as waiting, and the first device of a member
  that holds a document at its newest version seals its whole state, bound
  and chained like a commit, in the new epoch. The snapshot is a version
  of the document of its own, which the next commit follows. A new member starts from it; what was
  before stays closed to them, as messages do ("from when you joined"). A
  person's own new device reads history from their key backup, as for
  messages.
- **A wrong snapshot shows.** Its author is a member who could have left
  something out, by fault or on purpose. Every other device that holds the
  document at that version compares the two, which must be equal. Where
  they are not, it seals an objection with its own state: the server keeps
  the first snapshot, which nobody can replace, and one objection per
  member and snapshot. While a snapshot has objections, a device shows who
  sealed which text and only reads.
- **Settling.** Whoever may post chooses one of the texts. Their device
  sends a settling commit on the newest version, which names the chosen
  snapshot or objection by its hash and carries no text. It is the one
  commit a device takes although its own state differs: it checks the
  sender as always, takes the named text and goes on from there. After a
  split the hash of the entry before differs too, so a settling, and the
  snapshot asked for before it, names the last entry of each half: at most
  64, of the texts that can be chosen alone, and what each writer held
  before what they name beside it. A device
  that cannot find the named text among the snapshot and its objections
  stops and does not guess. Before
  choosing, the person sees who changed the document since the snapshot,
  as the server lists it and so also after a reload: none of the texts has
  those edits. They may keep their own text as a new document. A split ends the same way: the
  device that finds one asks for a snapshot at the newest version, others
  object, someone settles; a device that stopped does not hold the newest
  version, and objects with the last text it accepted, or its half's text
  could not be chosen. So neither a faulty browser nor one wrong commit
  ends a document. When the epoch changes before that, the devices that
  sealed the snapshot and the objections seal them again in the new epoch;
  a text nobody sealed again can no longer be chosen by who joined since.
- **Starting anew.** A device away for longer than the entries it needs are
  kept, or that was listed an older version than it holds, or stopped at a
  sender it does not trust, or that is listed a document again which the
  server had said was deleted, has no text of its own to offer the others: it
  says so and goes on only when the person has it start from the newest
  snapshot, without comparing. An entry of a sender it does not trust that
  stops it again there it answers with a snapshot of the text before, so the
  others go on after it too; where the newest snapshot is itself such a
  sender's, the device keeps the text it had and offers that. So no one
  member can end a document. Of a deleted document a device erases the
  text, the snapshots and the unsent edits, and keeps its id with the last
  version it had. It asks which are gone as the page starts, after its key
  backup was restored, as the conversation is opened and when it hears of a
  deletion: for each it keeps that the conversation's list does not have,
  and only a 404 erases it. An id it had as a sealed document is never opened as one
  the server can read.
- **Comments and versions** are the devices' work: a comment's range is
  sealed with its reply and every device moves it; the versions a person
  sees are the snapshots they can open, and restoring one first seals the
  text it replaces. One larger than a commit may be is restored in several, with
  another snapshot where someone wrote between two of them;
  one the rules do not allow is refused with an error.
- **What there is not.** No agent reads an encrypted channel, so nothing
  that automation does is there: no edit or suggestion of an assistant or
  a workflow, no edit by blocks, no document made with a text and no tool
  of the assistants. The server refuses each (409) and lists no such edit.
  Its search has no such document in its index and does not find one, also
  not by title: the device's own index does, on that device alone, from
  the documents it holds.
- **Retention** deletes sealed commits and snapshots older than the period
  once a later snapshot without open objections covers them. So that one
  always does, the server
  also marks a document as waiting when half the period has passed since
  its last snapshot and it was changed since; that snapshot is made and
  objected to like one of a new epoch. A hold keeps them and the export contains them
  as ciphertext.
- Live blocks: `poll` shows a poll of the same conversation, tallied on
  the device; the server learns that somebody looks at that message, as in
  the conversation. `entries`, `query`,
  `recent` and `data` need the server's reading and show that they are not
  available here.
- No automation: an encrypted channel is no place of a workflow, so
  upkeep is not switched on there, and a run whose place is one fails at
  its step, which pauses the workflow. Assistants in encrypted
  channels are decided separately.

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
  5. The leaf's credential names the voter the server lists it under, and
     its key is the one that device was certified with; the ballot of a
     leaf with another key is dropped as none.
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
- **Anonymous ballots** use blind signatures (RFC 9474); the exact
  protocol, its limits and its tests are in
  [Anonymous ballots](../reference/anonymous-ballots.md). In short:
  - The poll has a signing key of its own. Its public half, whether votes
    may change and when the poll closes are sealed in the poll's message,
    and devices go by these alone, so the server cannot mark members with
    keys of their own or ask some for an open ballot. The poll closes
    only at `closesAt`, 15 minutes to 30 days ahead.
  - As a member votes, their device makes a voter key for this poll and
    has the server sign it blindly, once per member. The request is
    signed by the device and names a digest of the poll the member was
    shown, and the page shows a code of it, so members find out if a
    server and one of them show the others different polls.
  - The ballot goes later, after a random wait of up to an hour, in a
    request without session that the server neither logs, traces, audits
    nor counts against an address. It carries the token, is signed by the
    voter key and is sealed under a secret of the poll, derived from the
    exporter secret of the poll's epoch, for every voter the same, padded
    to one length. A later
    revision by the same voter key replaces it where votes are
    changeable.
  - The server stores requests and ballots without times and lists
    neither while the poll is open. Closing deletes the signing key and
    writes both lists anew, sorted.
  - Each device then verifies the requests against the devices of that
    time, and every token and ballot, and counts. Ballots beyond the
    members proven to have asked for a token are named in a warning, and
    no result shows where they could change the outcome. It says when its
    own ballot is missing, and shows a
    code of poll and box by which members see that they were shown and
    counted the same.
  - The server deletes fewer than three ballots as the poll closes and
    lists none; devices keep the same minimum.
  - A device that was not in the group when the poll was posted, or was
    restored from the backup, neither votes nor counts.
- **What it does not hide.** The server sees the address and time of
  the request that brings a ballot. One that holds back tokens or keeps
  refusing ballots can find out whose a ballot is, and a backup made while
  a poll is open holds about the order in which tokens and ballots came.
  A server that works with one member can fill the ballots of those who
  took a token and sent none, and replace others, which only their
  voters' devices notice. In a group of three, two members who compare
  notes know the third's vote. Of open ballots the server can withhold a
  ballot from the list, or put back one its voter replaced, as it can
  withhold any message: devices see only what it lists. The server does
  not compare a ballot with the channel's messages or other ballots, so a
  member can hand in a message's ciphertext, or another's ballot, as
  theirs; devices drop it, holding each ballot to its leaf's credential
  and the poll inside.
- **Evaluated and not used.** A tally by threshold decryption with a
  zero-knowledge proof per ballot (Helios, ElectionGuard) would also
  hide single ballots from the members' devices. Unlinkable ballots
  already give anonymity, and since devices open every ballot they
  check validity directly, so no proof is needed. No audited library
  for the browser offers it; building it on audited curve primitives
  (`@noble/curves`) would be a protocol of our own. Linkable ring
  signatures would need no issuer, with the same lack of a library.
- **Libraries.** RFC 9474 in Go: `github.com/cloudflare/circl`
  (`blindsign/blindrsa`); in the browser: `@cloudflare/blindrsa-ts`, which
  computes on `sjcl`. Neither has a published audit we know of, like
  ts-mls.
- **Review.** Independent reviews inside the project, made by AI agents,
  examined the design; no outside cryptographer has yet.

Until a feature comes to encrypted channels, it shows there that it
is coming, not that it is missing for good.

## Limits

Each is a default an admin changes, up to a ceiling from the operator's
configuration: a poll's in chat's workspace settings, a document's
with `setDocumentPolicy`.

| Limit | Default | Ceiling |
|---|---|---|
| options of a poll | 20 | 20 (the form's catalog) |
| documents per conversation | 200 | `DOCUMENTS_MAX_PER_CONVERSATION` |
| blocks per document, size of a document's state | 2,000, 2 MiB | `DOCUMENTS_MAX_BLOCKS`, `DOCUMENTS_MAX_STATE_BYTES` |
| live blocks per document, of them `query` | 40, 10 | fixed |
| steps of one commit, depth of blocks in each other | 200, 32 | fixed |
| time to apply one commit, versions and steps it may be behind | 1 s, 1,000, 2 MiB | fixed |
| size of one commit | 256 KiB | `DOCUMENTS_MAX_COMMIT_BYTES` |
| blocks one edit changes, suggestions that wait in a document, edits it keeps for undo | 50, 20, 100 | fixed |
| text of the suggestions, and of the edits kept, past which none is added or the oldest go | 2 MiB each | fixed |
| markup of a Markdown text: one that would take the parser up to seconds is refused | | fixed |
| commits per person and minute | 600, one more for every 16 KiB and 50 ms of one, the reading of its Markdown included | fixed |

`setDocumentPolicy` also narrows who creates documents (default:
whoever may post). Who creates polls (the same default) and the
default autonomy are chat's workspace settings.

## API, compatibility and rollback

Every function is an operation, usable with an API key and through MCP
`call_api`, among them `getDocument`, `editDocumentBlocks`,
`sendDocumentCommit`, `listDocumentCommits`, `listDocumentVersions`,
`restoreDocumentVersion`, `setChannelDocument`, `setDocumentPolicy` and
`deleteDocument`; the MCP task tools `create_document`, `edit_document` and
`create_poll` are the assistants' tools declared once. Tag
`channel-documents` with the scopes `channel-documents:read` and
`channel-documents:write`, within a key's channels: `documents:read` is a
person's own Google files, and a key that holds it must not gain these.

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

## Consequences

- `BACKLOG.md` and the product page lose polls from what is postponed.
- In an `act` channel, confirmation no longer decides whether an entry
  counts; `inEffect` does. What an assistant wrote counts until someone
  undoes it, unless it is from foreign input (see Autonomy), so the `by` mark, the history and the undo carry the trust
  the gate carried.
- `module.Held`, the search port and the channel's autonomy are new
  parts of the core, which ADR 0037 and [Templates](../explanation/templates.md) use too.
- The api gets a young package that reads what clients send, resting on
  one person; the port in `documents`, the cross-test, the bounds and
  its small size are what bound that.
- The web app gets a small part of its own for writing together, whose
  mistakes would cost people text; the simulated sessions and the
  scenarios of the trial are its tests.
- People who type at the very same place at the same moment may see
  their words mix.
- Undoing one change is as fine as a block, not as a keystroke, and
  refused where someone changed the block since.
- No cryptographer outside the project has reviewed anonymous sealed
  polls yet.

## Alternatives weighed

- **Yjs**: see the comparison under "Writing together".
- **Operations on whole blocks**, of our own making: people would take
  turns in a paragraph, and the binding to the editor would be ours to
  prove.
- **Another editor**: Lexical, Slate, Plate and BlockNote write together
  through Yjs too; CKEditor 5 does so in its paid product.
- **Another format**: Loro's and Automerge's bindings to ProseMirror and
  their pure Go ports are little used.
- **A server that stores what it cannot read**, trusting a rendering
  each browser sends: search, exports and holds would rest on what a
  client claims.
- **A second runtime** beside the api (Hocuspocus, ShareDB, Etherpad) or
  inside it (JavaScript in V8).
- **The channel document as sections in `memory`** (the first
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

