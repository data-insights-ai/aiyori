# 0038 Channel document and polls

## Context

A channel's state is spread over its messages. The record (decisions,
open questions, action items; `internal/modules/memory`) holds what
people confirmed, but nothing says what the channel is for, which links
matter or what happened last week, and a new member reads back for an
hour. Teams also decide by asking everyone, which today is a message
and a count of reactions: no single choice, no deadline, no result
anyone confirmed. Polls were postponed as a plugin (`BACKLOG.md`);
there is no plugin runtime (ADR 0018), and a poll's votes need the same
retention, erasure and legal hold as a form's answers.

Two designs are drafted beside this one and share its words: assistant
templates (ADR 0039) and workflows across channels (ADR 0037).

## Decision

### Words

These mean one thing each, in the API, the web app's texts, the
assistants' tools and all three designs.

| Word | Means |
|---|---|
| record | a channel's confirmed entries (`memory`) |
| entry | one thing the record keeps: a `decision`, a `question` (open until answered) or an `actionItem` (owner, due date, open until done) |
| document | the channel's page: its sections of text and its record, shown as one |
| proposal | an entry or a change of a section in state `proposed`: visible to the channel, counting for nothing, read by no assistant as fact |
| confirmation | a person who may post in the channel makes a proposal count, as proposed or edited, or rejects it; a rejected proposal is deleted |
| approval | a named person's yes or no that lets a run or a workflow go on; it confirms nothing by itself |
| tool confirmation | the asker's yes to one tool call (ADR 0031) |

Automation proposes and never confirms: an assistant's run, an upkeep
run, a closed poll and a workflow step all create proposals. Only where
a person approved that very item in the same run (a workflow's approval
step by someone who may post in the channel) is it stored confirmed,
with the approver as `confirmedBy`.

### The channel document

- **It belongs to `memory`**, which already is "what a channel
  remembers": a part `internal/modules/memory/internal/document` beside
  `record`, in the schema `memory`, under the tag `memory`. No new
  module: it has no data, switch or owner apart from the record's.
- **Sections.** `purpose`, `links` (key links and files) and `recent`
  (what happened recently) are Markdown texts of the document.
  Decisions, open questions and action items are not copied: the
  document shows the record's confirmed, open entries, which stay the
  only store. `getChannelDocument` answers all six in one read.
- **One propose-and-confirm model.** A change of a text section is a
  proposal like an entry's: `proposeChannelDocumentChange` (a person, a
  key, an assistant's tool `propose_document_change` beside
  `propose_entries`), `confirmChannelDocumentChange` with an optional
  edit, and delete to reject. A section holds at most one proposal; a
  newer one replaces it, and a direct edit of the section deletes it,
  since it was written against the old text.
- **`recent` is not confirmed.** It is a digest like `/catchup`,
  replaced by each upkeep run, marked as written by the assistant and
  never read back as fact. People cannot edit it; an owner switches it
  off with the upkeep.
- **Direct edits.** Who may post in the channel edits `purpose` and
  `links` (`updateChannelDocumentSection`) and the entries as today. An
  edit names the version it changes and answers 409 on an older one.
- **History.** `memory.changes` keeps every confirmed change of a
  section or an entry: the text, who proposed, who confirmed or edited,
  when. `listChannelDocumentChanges` reads it. Rejected proposals leave
  no history.
- **Permissions are the channel's.** Reading: who reads the channel,
  API keys within their channels and the scope `memory:read`. Editing
  and confirming: who may post there. Upkeep settings: the channel's
  owners and admins.
- **New members.** A member with no read position in the channel opens
  it on the document. The server keeps no extra state for it.
- **Realtime.** `channel-document.changed` with the channel's id on the
  channel's topic; entries keep `channel-entries.changed`. Clients
  refetch.
- **Search.** Chat's search defines a narrow port for texts a channel
  keeps outside messages; `memory` fills it with the sections and
  confirmed entries. The search filters by the audience's channels
  before it asks, as for messages, and a hit links to the document.
- **Retention.** History follows the channel's period from when each
  change was written. The current text of `purpose` and `links` stays
  while the channel exists, as its topic does. `recent` is rewritten
  only from messages still kept and removed with the next sweep once
  none is.
- **Legal holds and eDiscovery.** A hold that names the channel keeps
  the document's sections and history: every removal takes the holds
  lock shared and asks in its transaction (ADR 0023). The export gets a
  new slot, `module.Held`: the holds module asks every module for what
  it keeps of a held conversation and writes it as `record.jsonl`
  beside the messages, under the signed manifest. The record's entries
  go through the same slot, which closes the gap ADR 0023 names.
- **Personal data.** A person's export lists the changes that name
  them (`channelDocumentChanges`); erasure drops the name and keeps the
  text, as for entries.
- **End-to-end encrypted channels have no document.** The server cannot
  read one, so no upkeep, search or readable hold. A sealed document
  edited by members' clients would need its own ordering of concurrent
  edits, and its history is sealed to the epoch it was written in, so a
  new member, whom the document is for first, could read none of it
  until a member's client sealed it again. It also would be a second
  record model, while ADR 0006 already keeps no record there. Members
  pin a message instead.

### Upkeep

- **Off by default, switched per channel by its owners.** The
  channel's settings show the switch, the assistant that keeps the
  document (a member assistant), the last run, the month's runs and
  cost, and why it is paused.
- **A run kind `upkeep`.** It reads the messages since its last run,
  the document and the record, as material. Its only tools are
  `propose_entries` and `propose_document_change`; it posts, reacts and
  asks nobody, and writes `recent`. It links each proposal to a message
  it read.
- **Debounced, not per message.** `message.posted` of a person marks
  the channel as changed. A run starts once the channel was quiet for
  `AI_UPKEEP_QUIET` (10 minutes), at the latest `AI_UPKEEP_MAX_WAIT`
  (2 hours) after the first unread message, with at least five new
  messages of people, and within
  `AI_UPKEEP_RUNS_PER_CHANNEL_PER_DAY` (6).
- **The channel side pays** (`billing.ResolvePayer`, as observe mode).
  At a cap or a billing refusal upkeep pauses and says so; a change of
  key, limit or policy lifts the pause.
- **What a run reads.** The confirmed text of `purpose` and `links`
  comes to an assistant's run with the record, as one data part, never
  as instructions; proposals and `recent` do not. A template's
  assistant (ADR 0039, the onboarding buddy) reads the document this
  way and needs no access of its own.
- **Templates.** A template (ADR 0039) seeds a section only through
  `proposeChannelDocumentChange` as the person who applies it: a
  proposal, which a person confirms. It does not switch upkeep on,
  which spends the channel's money; an owner does that in the channel.
- **It runs on the workflow engine, as a built-in workflow.** Upkeep
  is one fixed definition: the trigger "the channel was quiet after new
  messages" and one assistant step of kind `upkeep`. Owners see it in
  the channel's list of what runs by itself, with the same switch, run
  log and cost as their own workflows; its steps are not editable. It
  does not get a scheduler of its own. Should workflows ship after
  0.5.0, upkeep starts from the api's tasks round, which opens due
  tasks and rule reminders today, behind the same switch and settings,
  and moves onto the engine without a change of the API.

### Polls

- **A poll is a message with a form** (chat's `forms`), in a part
  `internal/chat/polls`, not a module: it is posted in the message's
  transaction, and its votes are the form's answers. Deleting, retention,
  a person's export, erasure, legal holds and the eDiscovery export
  therefore treat a vote as they treat an answer today, with no new
  removal path.
- **The question is the message's text**, so search, notifications,
  link to the message and the export show it. `postMessage` takes
  `poll`: 2 to 20 options, single or multiple choice, anonymous or
  named, an optional `closesAt` and `remindAt`, and
  `proposesDecision`. The stored form is derived from it (a
  `ChoicePicker` and a `Button` with the action `vote`), so
  `answerInteraction` is the vote and a client that knows forms but not
  polls still works. `Message.interaction.poll` adds the options with
  their counts, the number of voters and the caller's own choice.
- **Results are live**: a vote sends `interaction.answered`, and
  clients refetch the message.
- **Anonymous means not stored.** An anonymous vote stores that the
  person voted, without the choice, and raises the option's count in
  the same transaction. The sender, admins, a person's export and a
  hold see who voted and never what. Named polls list who chose what to
  every reader of the channel.
- **A vote is final**, as every answer (ADR 0023: answers are never
  taken back); the form has an explicit Vote button.
- **Closing.** The sender or a channel owner closes a poll; the api's
  poll round closes it at `closesAt`. At `remindAt` the round notifies,
  once, those who may vote and have not (source `poll`, by each
  person's notification settings); not in a large conversation
  (ADR 0032), where a notice per member costs too much.
- **Outcome as a decision.** Closing writes the server event
  `poll.closed` with the message's id. With `proposesDecision`,
  `memory` hears it and proposes a decision in the poll's author's
  name, linked to the poll: the question, the option with the most
  votes and the counts. A tie or no vote proposes nothing. A person
  confirms it as any proposal. This works with assistants and workflows
  switched off.
- **In a workflow** a poll is the step "ask the channel": the step
  posts a message with `poll`, the run waits for `poll.closed`, and the
  outcome (options, counts, winner or tie) is the step's result. What
  follows proposes, by the rule above. `poll.closed` and
  `interaction.answered` are trigger events of the engine; a form
  trigger and a poll are the same interaction.
  A question with free answers (a standup's) is the same step with a
  form each person answers once; a poll is for a choice.
- **Where people start one.** The composer's "+" opens a dialog
  (chat's feature, folder `polls`); `/poll Question | A | B` is a
  built-in command run on the server with the defaults (single choice,
  named, no deadline); the API and MCP through `postMessage`.
- **Assistants** get the tool `create_poll` on a mention or in a
  direct conversation with them: it posts the poll in the conversation
  of its trigger as the assistant. It is a writing tool, so the asker
  sees the question and options and says yes first, unless a trust rule
  of ADR 0031 allows it; a tainted call always asks. Observers, event
  rules and upkeep get no such tool.
- **End-to-end encrypted channels have no polls**, as they have no
  forms: question and options would reach the server in plain text. A
  tally on the clients would show every member every vote, so no
  anonymous poll, and the server could hold nobody to one vote or a
  deadline.
- **Accessibility and phone.** Options are a radio or checkbox group in
  a `fieldset` named by the question; each result is text ("3 of 7
  votes, 43 %") beside its bar; a count that changes is announced
  politely; the dialog and the poll use the design system's components
  and stack at phone width.

### Compatibility

All of it is additive (ADR 0033): new operations and optional fields,
for 0.5.0. Migrations expand only: new tables in `memory`, nullable
columns on `chat.interactions` and an index built concurrently.

## Consequences

- `BACKLOG.md` and the product page lose polls from what is postponed.
- The record stays the one place a decision or action item lives; the
  document adds text sections and history around it.
- `module.Held` is a new slot, and chat's search a new port; both are
  filled by `memory` first.
- Upkeep depends on the workflow engine's trigger for a quiet channel
  and on a step that runs an assistant with a fixed run kind.
- A release rolled back to 0.4 shows a poll as a form: its votes are
  stored with their values and not counted. The poll round counts
  uncounted answers when it closes a poll and blanks the values of an
  anonymous one.
- A vote cannot be changed; a mistaken vote stays.

## Alternatives

- **A `polls` module with its own schema**: its votes would need their
  own hold, export, erasure and retention, and the post would span two
  schemas.
- **Reactions as votes**: no single choice, no anonymity, no deadline.
- **A document module of its own**: a second store of decisions beside
  the record, or a module without data of its own.
- **The document as a pinned message**: no sections, no proposals, one
  author.
- **Upkeep on every message, or in observe mode**: cost per message,
  and an observer may only react and reply.
- **A scheduler of its own for upkeep**: a second engine beside tasks,
  rules and workflows, and a second place owners look for what costs
  them.
- **A sealed document or a client-side tally in encrypted channels**:
  see above.
