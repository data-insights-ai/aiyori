# memory

What a channel remembers and what a person tells their own assistants to
keep. A channel's record holds decisions, open questions and action
items: assistants propose them, and a person who may post there confirms,
edits or rejects each. A person's notes are for one of their own
assistants and only they see them. Assistants read both at the start of a
run, as data (`docs/explanation/assistants.md`, "Record and notes").

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (`memory.go`), the facade the assistant and workflows modules call (`facade.go`: `Propose` and `Remembered`, which the record answers through the port `Record`, `Decided`, `Entry`, `FollowUpsDue`, `NotesFor`), the entries' and notes' types (`entry.go`, `note.go`), ports in `ports.go` (`Store`, `Chat`, `Accounts`, `Reminders`), errors, events, compliance in `personal.go`, `visitor.go` and `held.go` (legal holds) |
| `internal/record/` | the channels' record on the root: proposing and listing (`entries.go`), whether automation's entries are in effect (`autonomy.go`), a closed poll's decision (`polls.go`), confirming, editing and removing (`changes.go`), an action item's owner (`actionitems.go`), what a run reads (`remembered.go`), what chat's search finds (`texts.go`: the entries in effect), the live block `entries` it brings to documents (`liveblocks.go`) and what a legal hold's export has of it (`held.go`) |
| `internal/notes/` | a person's notes for their own assistants on the root (`notes.go`) |
| `internal/postgres/` | `Store` on the schema `memory`; migrations, its logins' rights (`rights.txt`, `rights-work.txt`), sqlc queries, generated `gen/` |
| `internal/httpapi/` | the operations of `api/modules/memory.yaml` (tag `memory`) and the module's personal data (`Personal`: `assistantNotes`, `channelEntries`, `StageData`) |
| `memorytest/` | in-memory fakes of `Store` and `Accounts`, the parts on a service as the wire builds them (`PartsOf`) and `Harness`, the module on the real chat and reminders services on their fakes |
| `wire/` | the module's composition root: the facade, the record and the notes in the api and the work role, the facade offered to the assistant module (`Offers`), and its hearing of `message.deleted` and `poll.closed`; `wire/wiretest` builds it on `memorytest` |

- A proposal that waits (`state` proposed, not in effect) is kind
  `recordEntry` of notify's `/proposals` (`record/waiting.go`): listed
  for every person who may post in its channel, accepted with
  `ChannelEntryConfirmation`'s edits or rejected there. An entry
  automation put in effect is not listed but decided the same way.
  `proposals.changed` goes to the channel with each change.
- Only a person who may post in the channel confirms, edits or removes
  an entry. An entry by automation (an assistant's run, a workflow's)
  is in effect at once in a channel that acts (chat's
  `Service.Autonomy`, and the workflow's own setting, `Proposal.Propose`):
  `Entry.Acting`, with its `By` and its `state` still `proposed`, which
  only a person changes. It is a proposal in a channel that proposes,
  and in every channel when it carries foreign input: a URL or mention,
  or an action item's owner automation chose, that the run's material
  (`Proposal.Material`) carries only in text no person who may post
  there wrote (`internal/chat/foreign`, `record/autonomy.go`; docs/explanation/documents-and-polls.md). The
  entry names where those came from (`Entry.Foreign`), as far as the
  channel's readers may see it: a message of the channel by its id,
  every other text by its kind alone. An entry in
  effect counts as a confirmed one does: its owner is told and reminded
  from the start, it comes due for the event rules and workflows (`FollowUpsDue`, a
  question from its creation), whoever may post closes it, and a deleted
  message unlinks it. A run reads the entries in effect (`Remembered`),
  each marked whether a person confirmed it or automation wrote it
  (the assistant's `reading.Record`).
- A closed poll that records its decision (`recordsDecision`, chat's
  `poll.closed`) adds it with `By` "poll", proposed by the poll's sender
  and linked to the poll: the question, the option with the most votes
  and every option's count (`record.Service.PollClosed`, read with no
  caller through chat's `polls.Service.Outcome` and `Bodies`). A tie, no
  vote or an end-to-end encrypted channel adds nothing. It is in effect
  or a proposal as automation's entries are, with no run's material
  compared: a poll whose sender is no person (an assistant, an
  integration, a relayed copy) carries foreign input in every URL and
  mention, named as the poll's message; a person's poll acts only while
  its sender may post there. Its id is fixed by the poll, so the event
  heard again records one decision, and a person's removal or rejection
  of it keeps a `Rejection` of no run, so it does not come back; no
  `channel-entry.decided` goes out for it. A record at its bounds
  (`MaxProposed`, `MaxEntries`; `record.ErrFull`) takes no decision: the
  module logs a warning with the channel's and the poll's ids and does
  not try again, since only a person makes room. It needs no assistant
  or workflows module.
- A workflow's account proposes entries from the messages it posts. A
  module that may propose twice (a retried job) fixes the entry's id
  first (`NewEntry.ID`) and gets the entry it proposed.
- End-to-end encrypted channels keep no record (ADR 0006).
- An action item's owner is notified in the transaction of the change or
  proposal that puts it in effect, and reminded from before it
  (`notify.Request`, `reminders.Service.RemindOf`).
- Every change sends an event with identifiers only:
  `channel-entries.changed` to the channel, `agent-notes.changed` to
  the person. `channel-entries.changed` names what happened to the entry
  (`EntryChange`: written, confirmed, done, changed, removed; none when
  it went with its message, an erasure or retention), and modules hear
  it (`module.Provides.Emits`): the workflows module's `recordChanged`
  trigger reads the entry with `Entry`, as the workflow's owner, and its
  overdue entries with `FollowUpsDue`.
- A workflow's proposal that is not in effect writes
  `channel-entry.decided`, with its message, for the modules alone
  (`identity.ServerTopic`, `module.Provides.Emits`) when a person
  confirms it, when a person rejects it, and when its message is
  deleted, by anyone and however (`ForgetMessage`), which takes the
  proposal with it. The workflows module wakes the entry step that waits
  on it. A rejection and a deleted message also keep a `Rejection` (the
  table `rejected_proposals`, by the entry's id; every retention sweep
  prunes those older than `KeepRejections`, 31 days, with
  `PruneRejections`, apart from any channel's period and also on a host
  without one): the run that proposes the id
  again (a job that runs again) gets it back marked `Rejected`, not
  stored. `Decided` reads the decision: accepted once confirmed,
  rejected with a `Rejection`, else open, also for a proposal that went
  without anyone's decision (retention, an erasure). It checks no
  caller. A rejection is its run's: another run proposing its id, or
  asking `Decided` of an entry or rejection not its own, gets
  `ErrConflict`, as an id of another channel does.
- Compliance exports, erases and expires entries (`AllOf`,
  `ErasePerson`, `Expire`; `docs/adr/0016-retention-and-personal-data.md`).
  What a legal hold covers stays (docs/explanation/legal-holds.md): one
  rule decides (`Coverage.Covers`), asked under chat's holds lock in the
  transaction. An erasure leaves the names on held entries; the
  retention sweep erases them once no hold keeps them (`ForgetErased`).
  A change or removal of a held entry keeps what it was (`Keep`, the
  table `kept_entries`), which no operation shows; the sweep removes it
  once no hold covers it (`ReleaseKept`), and the hold's export has it
  in `record.jsonl` (`record.Held`, the slot `module.Held`).

The module reads no other module's tables.
