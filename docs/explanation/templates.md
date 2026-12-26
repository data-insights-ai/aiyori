# Templates

The decision is part of [ADR 0037](../adr/0037-workflows.md); this page holds how it works and why.

A new workspace has channels and an AI key, and no assistant that does
anything by itself. Setting one up takes an assistant with a model and
instructions, a place it is a member of, a workflow that starts it and,
for some uses, a skill or a document: several screens and knowledge of
each. Teams should see within minutes what Aiyori does beyond a chat,
and a team that built a setup that works should be able to hand it to
the next team.

## A template is a bundle and owns no engine

A **template** is a definition that names, for one use, an assistant
and the **parts** around it:

| Part | Is | Created through |
|---|---|---|
| `channel` | a new public or private channel with a name, a topic and labels (ADR 0037), its members and its invited guests | `createChannel`, `addChannelMember`, `createInvites` |
| `agent` | a new agent that runs in Aiyori, with model and instructions, or an existing one | `createAgent` |
| `membership` | the assistant as a member of each chosen channel | `addChannelMember` |
| `dataset` | an empty [data set](../explanation/data-sets.md) of the channel, with its columns and key | `createDataSet` |
| `workflow` | a workflow definition of ADR 0037, scope `channel` or `person` | `createWorkflow` |
| `skill` | an Agent Skills folder bound to the assistant | `createSkill`, `approveSkill` |
| `document` | a new document, or text for a section of the channel's document | [Record, documents and polls](../explanation/documents-and-polls.md)'s create and edit operations |

Triggers, schedules, waiting, retries and steps belong to workflows
(ADR 0037). A template holds none: once applied, its workflow is an
ordinary workflow, its assistant an ordinary assistant, its document an
ordinary document, each listed, edited, paused and removed where every
other is. No run reads a template's tables, and removing the templates
module changes nothing that was applied.

Trust rules and observe mode are never parts: a trust rule needs a
browser session ([Trust rules](../explanation/trust-rules.md)), and observe mode spends the channel side's
money on every message. Both stay a step a person takes by hand. AI
keys, connector sign-ins and policies are no part kinds either: they
create access (ADR 0009), and applying has to work with an API key. A
guest invitation creates access too: it is part of applying only in an
admin's browser session (below).

## Definition

One document with one schema, whoever wrote it: `id`, `version` (a
whole number that rises with every change), title, summary and
parameter labels per language, the parameters, and the parts. A
`workflow` part holds the JSON of `createWorkflow`, with its kinds from
`listWorkflowKinds`.

A parameter has a name and a type: `channel`, `channels`, `person`,
`people`, `addresses` (guests to invite),
`text` (with a maximum length), `words`, `timeOfDay`, `weekdays`,
`timeZone`, `choice`. A definition has no conditions and no loops
beyond "one part per chosen channel".

**Rendering.** A parameter is written between double braces as
`params.<name>`. ADR 0037 writes a workflow run's values in the same
braces, `trigger.x` and `steps.<id>.x`; the two never meet, because
they are resolved at different times:

1. Applying replaces every reference that starts with `params.` and
   nothing else. Any other reference in a `workflow` part stays as
   written and reaches `createWorkflow` unchanged, where the engine
   resolves it in each workflow run.
2. In a text field the value is put in as text. A value that contains
   two opening braces is refused, and so is a field whose references
   differ once the values are in from the run's references its text
   has: a value's single brace, beside the text's or another value's,
   cannot become a reference to a run's data. A part's place takes
   nothing but a `channel` or `channels` parameter, or the name a
   `channel` part has in the definition (`as`), written like one. An
   `as` also names a `dataset` part, for a step that writes it and a
   document's live blocks, and on the `agent` part the applier's direct
   conversation with it, for a step's place in their own workflow. In a
   workflow's name and in the text of its steps a channel is put in as its
   name, as the applier reads it then.
3. A field that holds a place, a person or a time takes a parameter
   only as its whole value, of the matching type (`channel`, `person`,
   `timeOfDay`, `weekdays`, `timeZone`), and receives the typed value.
   The target is then written in the definition by the applier, which is
   what ADR 0037 asks of a target.
4. Outside a `workflow` part (instructions, a skill's files, a
   document's text) only `params.` references exist; any other pair of
   braces is text. In a document's text a channel or a data set is
   written as its id, for a live block's link.

`validateAgentTemplate` checks a definition without storing it:
unknown fields, a placeholder without parameter, a parameter nobody
uses, a parameter of the wrong type in a typed field, and, rendered
with the definition's example values, each part against the owning
service (`validateWorkflow`, the skill format, the assistant's limits).
The same check runs in a unit test over every shipped definition, so a
broken one fails `make test`.

## Shipped and written templates

| Source | Kept | Texts | Changed by |
|---|---|---|---|
| shipped | YAML files in the binary, in the module's folder `definitions` | English, German, Spanish | a release |
| written | `templates.definitions`, scope `person` or `workspace` | at least one language | its author; a workspace's also admins |

- Every member (no guest) writes templates: `createAgentTemplate`,
  `updateAgentTemplate` (names the version it changes, 409
  otherwise), `deleteAgentTemplate`. A `person` template is seen
  only by its author, a `workspace` template by everyone but guests,
  with its author's name. By default every member may publish a
  `workspace` template; the policy narrows it. An admin also changes
  and deletes a `workspace` template of someone else, never its scope.
- The server counts the version: the one a definition holds is
  replaced. A definition is checked when it is written and again when it
  is applied, as a later release may know less or more kinds.
- **Save a setup as a template.** `draftAgentTemplate` takes an
  assistant and the workflows, skills and documents the caller names
  and may read, and returns a definition without storing it: each
  channel and time becomes a parameter, as does each person a workflow
  names. A time keeps its current value as its example; a channel,
  person or address gets a neutral placeholder marked as an example,
  never the current value. In every text the ids, the names of accounts
  and channels, mail addresses and the workspace's own address are
  replaced by neutral words. A name of several words is found in any
  case and with any separator (`bob-miller`); one word alone in a
  sentence only as the account writes it, as many are ordinary words too.
  The path of a skill's file loses names in any case, addresses and ids,
  and the skill's texts name the file by its new path; `SKILL.md` stays.
  The agent keeps its own name, and the columns of a data set and the
  steps of a workflow theirs, since cells and references use them.
  What no list of the workspace holds, such as a customer's name in a
  sentence, stays: the caller reads the draft,
  edits it and creates the template.
- A draft has one agent. The data sets a workflow fills or a document
  shows come along empty, by their columns. Refused, with the place in
  the request, are a workflow that names another agent, writes into a
  direct conversation with others or runs in every channel with a label,
  a skill with a file that is no text, and a document without text the
  server reads.
- **Export and import.** `getAgentTemplate` returns the definition;
  the web app saves it as a file. Importing is `createAgentTemplate`
  with the file's content. A file is checked like any definition and
  carries no identifiers, keys or approvals.
- A written template is its author's personal data (export field
  `agentTemplates`). Erasing the author deletes their `person`
  templates and takes their name off `workspace` ones (ADR 0016).

## Applying

Applying runs each part's operation as the applier, in the order of
the table above. A template has no permission of its own and adds no
gate: each part succeeds or is refused exactly as it would by hand,
with the applier's rights and, with an API key, the scope its operation
asks for.

- A `channel` part is created first, and the other parts may name it
  as their place, as they name a `channel` parameter: a channel per
  customer or project with a guest, its assistant and its workflows in
  one step. Its labels are the workspace's, by name; a template creates
  none, as only admins do. The applier needs the right to create a
  channel of that kind and to add each member. Guests are invited by
  address through the existing guest invitation, limited to that
  channel ([Guests](../explanation/guests.md)), only when an admin
  applies in a browser session, and last, after every other part
  succeeded, since a sent invitation cannot be taken back. Applied by
  anyone else or with an API key, the channel is created without them,
  and the preview and the answer list the addresses for an admin to
  invite. The preview lists the channel, its
  members and each invitation. Inviting is an operation of its own,
  `inviteAppliedAgentTemplateGuests`, which only a browser session
  reaches and which the web app calls as applying's last step: its
  answer holds the invitations' links, once, and the answer to applying
  may hold no secret, as an `Idempotency-Key` replays it
  ([API compatibility](../explanation/api-compatibility.md)). An address
  in several channel parts gets one invitation for all their channels,
  as a second would revoke the first. An address that cannot be invited
  undoes nothing and leaves the others invited. When a later part fails, the
  channel is archived and gives its name back, as chat deletes no channel.
- An admin creates an assistant of the organization; everyone creates
  their own; an existing assistant is used by whoever may add it to the
  place. With an existing assistant the template leaves its
  instructions alone: what the use needs is in the workflow's
  `agent` step.
- A `channel` workflow needs an owner or admin of the channel it
  belongs to, a `person` workflow the workflow policy's permission
  (ADR 0037). A workflow's name is unique in its channel and among a
  person's own: the preview refuses a part whose name the channel has
  already, and gives one of the applier's own a number after it.
- A skill is approved by applying when `approveSkill` would let the
  applier approve it by hand: one with scripts by an admin, any other
  by whoever manages it, with the digest of the files the preview
  showed, as `approveSkill` takes it. Otherwise it is created and
  waits, as a skill uploaded by hand does.
- A data set is everyone's who reads the channel, which the preview
  says; whoever applied narrows it afterwards in its settings.
- A document part writes directly, as the applier, where the applier
  may edit: a new document, or a section of the channel's document that
  is empty. The sections are Purpose and Links and files of the default
  layout, found by their heading in any of the app's languages. A
  section that holds text, or that the document no longer has, is left
  and the preview says so.
- A workflow is created enabled, except one that fills a data set: what
  it writes is shared with everyone who reads the data set, so it stays
  disabled until a person checked it and enables it. Applied with an API key, a version
  with a `call` or writing `connector` step asks its owner on each run
  until they confirmed it once in a browser session (ADR 0037).

What applying does is visible where the parts are, attributed to the
applier in the audit log, and undone by removing the applied template.
No step waits for an approval of its own.

`previewAgentTemplate` takes the same input as applying, writes
nothing and returns each part as it would be created: the rendered
texts, who pays each `agent` step (from `validateWorkflow`), whether
a key of the chosen provider is in place, each skill's files and
whether applying approves it, and for a part the applier may not
create the operation's refusal, or that its channel is end-to-end
encrypted, where a template puts no workflow, data set or document. Applying names the template version
and each skill's digest the preview showed, and is refused (409) when
the template changed since; it is refused while a part is refused. A part that fails after others were created undoes
those in reverse, and the answer names it.

Billing is unchanged: `billing.ResolvePayer` decides for each run
([How assistants are built](../explanation/assistants.md#who-pays), ADR 0037).

## Policy and limits

`getAgentTemplatePolicy` and `setAgentTemplatePolicy` (admins)
narrow what is open by default: who may apply, who may write `person`
and `workspace` templates, which shipped templates the gallery offers.
A hidden shipped template is neither listed nor applied by anyone, admins
included; what was applied from it stays. Admins apply and write
whatever the policy says. A narrower policy leaves stored templates as
they are, and their authors may still delete them.
The policy also holds the limits, each a default an admin changes: 50 written
templates per person, 500 in the workspace, 256 KiB and 30 parts per
definition, 10 channels in a `channels` parameter. What a template
creates counts against the bounds of workflows, skills and documents.

## Applied templates

Applying stores one row, `templates.applied`: the template's id,
source and version, the parameter values, the applier, the owner (a
person or none), and for each part its kind, the id of what was created,
the name the part has in the template and a hash of its content as
written. Of an `addresses` parameter it keeps the invitations' ids,
never the addresses. It serves updating and removing.

**Updating.** `previewAppliedAgentTemplateUpdate` compares the applied
template with its template's version now and returns each part with one
state and, where it changed, what it says now and what it would say:

| State | Means | The update |
|---|---|---|
| `same` | the new version writes what is there | leaves it |
| `changed` | the template changed it, the content is still as written | writes the new content |
| `edited` | someone changed the content since it was written | leaves it, unless the request names the part in `overwrite` |
| `added`, `removed` | the new version has a part more or less | creates or removes it |
| `gone` | someone removed it | leaves it gone, unless named in `restore` |
| `hidden` | another person's own workflow, which the caller may not see | leaves it, and keeps it with the applied template |

Nothing updates by itself, on a release or on a change of a written
template. `updateAppliedAgentTemplate` runs as the caller, with the
rights applying needs for what it writes, and names the template version
and skill digests its preview showed; when one of them, or a part named
in `overwrite` or `restore`, changed since, it answers 409.

One update or removal of an applied template runs at a time. It claims
the row (`claimed_at`) before it reads any part, so another one answers
409 and does nothing. The claim ends with it, or after ten minutes when
the server stopped.

- **Which part is which.** A part of the new version is the applied one
  of its kind with the same `as`, or else the same name, title, section
  or place as the template writes it; what is left is matched in order.
  So a part keeps its identity when others are put before it, and a
  renamed one is changed rather than removed and created. With a part per
  channel, each belongs to its channel.
- **What counts as content.** An assistant's name and instructions, a
  channel's name and topic, a workflow's name and definition, a skill's
  files, a data set's name and columns, a document's title and text. The
  labels, members and guests of a channel are applied once, as people
  change them while they work in it.
- **What is never written.** An existing assistant, and text in the
  channel's document. A data set gains columns and loses none. A
  document is edited as soon as somebody changed, renamed or replied to
  it or made it the channel's.
- **An updated workflow** is a new version of it (ADR 0037), whose owner
  is the caller. One that fills a data set is turned off until a person
  checked it, as after applying.
- **An archived channel** is gone and is not restored: whoever wants it
  back opens it again.
- **Values.** The stored ones stay. A parameter that is new, or whose
  value no longer holds, asks for one in `values`; a value for any other
  is refused, since another channel or person is another application of
  the template. The guests of a new `addresses` parameter are optional,
  as the row keeps no address.
- **Failures.** While a part is refused nothing is written. A part that
  fails undoes the changes before it, but for columns a data set gained.
  Every write and every undo is made on what was read: a part somebody
  changed meanwhile keeps their text and is a conflict, and one they
  changed before the undo is named in the answer.
  Undoing writes a workflow's old definition as the caller, who owns it
  from then on; one another person owned is therefore put back turned
  off, so that it never runs with the rights of someone who did not
  enable it, and the answer names it, as it names one that was not
  enabled. An undo enables no workflow that somebody stopped meanwhile.
  Removing comes last, as nothing takes it back: when it fails, the row
  has the new version already and keeps the part, and updating again
  goes on from there. A channel the new version lacks stays.

**Removing** deletes the workflows and skills the template created that
still exist, takes the assistant out of the channels it was added to
and disables an assistant the template created, unless the request
says `keepAgent`. Messages stay. A document the template created
goes only while it is as applying wrote it: one somebody edited,
renamed, replied to or made the channel's stays, and so does text put
into the channel's document. A data set goes while it is empty, nothing
else fills it and no document of the template stayed. What is not found
counts as gone only while the caller reads the channel it was in:
otherwise removing stops there, since the applied template alone still
knows of it. Another person's own workflow is looked for first: while
there is one, removing is refused with nothing removed, until that
person removes the workflow. A channel the template created stays too, with its members and
guests, since people work in it; it is archived only when the request
says so (`archiveChannels`), by a caller who may archive it. An
existing assistant is left as it was. Deleting a template
leaves what was applied from it in place.

An applied template of a person is their personal data (export field
`appliedTemplates`, erased with the account); one without an owner
keeps its row and loses the applier's id. Erasing an account also takes
its id out of every applied row's parameter values (ADR 0016): the next
update asks for another person.

## Operations, audit, realtime

Tag `template`, scopes `template:read` and `template:write`, and
`template:admin-read` and `template:admin-write` for the policy
operations and an admin's changes to others' templates (ADR 0009); each
part needs its own operation's scope as well. `listAgentTemplates`,
`getAgentTemplate`, `validateAgentTemplate`,
`draftAgentTemplate`, `createAgentTemplate`,
`updateAgentTemplate`, `deleteAgentTemplate`,
`previewAgentTemplate`, `applyAgentTemplate`,
`inviteAppliedAgentTemplateGuests` (a browser session alone),
`listAppliedAgentTemplates`, `getAppliedAgentTemplate`,
`previewAppliedAgentTemplateUpdate`,
`updateAppliedAgentTemplate`, `removeAppliedAgentTemplate` and
the two policy operations. All others work with an API key and through MCP;
assistants get no tool for them in this version: an agent drafts a
template through `draftAgentTemplate` over MCP.

Each part's operation writes its own audit entry. On top, by
identifiers only: `assistant_template.created`, `.changed`, `.deleted`,
`.applied`, `.updated`, `.removed`, `assistant_template_policy.updated`.

`agent-template.changed` goes to everyone signed in for a shipped
or `workspace` template and to the author for a `person` one;
`applied-agent-template.changed` to the owner, or the admins. Clients
refetch.

## Module

A module `templates`: its schema, contract fragment and kill switch
have its name. It imports the
roots of `assistant` (assistants and skills), `workflows`, `datasets`
and `documents`, and chat's channels and membership; none of them imports it (ADR 0018, ADR 0037).

## Web app

**Assistants → Templates**: a gallery of shipped, workspace and own
templates; a template opens with its parameter form built from
design-system fields and, beside it, the preview of what will be
created; **Applied** lists the applied ones with "Update" (the diff
above) and "Remove". An assistant's page offers "Save as template",
the gallery "Import" and each written template "Export". English,
German and Spanish, at phone width, WCAG 2.2 AA.

## Shipped templates

These six are shipped. The web app's part of written templates, updating
and the policy is TPL-11.

| Template | Workflow | Other parts |
|---|---|---|
| Daily standup | `schedule` on the chosen weekdays and time: `post` the questions in the channel, `wait` until the chosen time, `agent` summarizes that thread's answers and blockers | agent, membership |
| Support triage | `message` in the channel, outside a thread and without the mention of an agent: `agent` answers in its thread: classifies, names who takes it by the team's own rule and suggests an answer from the record and the channel's document; it proposes the action item itself, when the applier's text says so | agent, membership |
| Onboarding buddy | `member`: `agent` welcomes the person with the channel's name, topic, record and document and answers in that thread | agent, membership, `document`: the channel's purpose, when its section is empty |
| Incident companion | `command` `/incident`: `post` opens the thread with a button; `repeat` asks there for the state every 30 minutes until someone presses it, for 8 hours at most; `agent` writes the timeline from the thread, then drafts the postmortem, which `document` creates as a document per incident | agent, membership, skill `postmortem` (the outline of `docs/reference/postmortem-template.md`), `document`: the outline, for an incident without a thread |
| Weekly digest | a `person` workflow per chosen channel, `schedule` weekly: `agent` reads the channel as the owner, threads included (not new replies to a thread older than what was read), and tells them its decisions, action items and risks in their direct conversation | the person's own agent |
| Dashboard | `webhook`: `dataset` writes the figure another system posts; created disabled | agent, membership, `dataset`: time, value and note, `document`: the latest value, its course and the rows |

Support triage has no `record` step: a step cannot take its owner from
an answer, and the agent, which named the person, proposes the entry with
its own tool (`propose_entries`), which people in the channel confirm. Who
takes what is a text and no list of people, as it says who for which
request; the agent reads the names as the channel's members.

The Incident companion starts by its command alone: a word in ordinary
talk, or in an answer about the incident, would open another one. The
timeline comes after the questions, as the thread is empty before.

## Consequences

- Scheduling and triggers exist once, in workflows. A template that
  needs a kind workflows lack waits for it.
- A workspace template is text a colleague wrote that becomes an
  assistant's instructions for whoever applies it. The preview shows
  every text and the author; the applier answers for applying it, as
  for instructions they paste.
- An edit to an applied part is kept across template versions, at the
  price of a row and a hash per part.
- Applying with an API key may leave a workflow asking on each run, a
  skill waiting or guests uninvited, where doing the same by hand
  would: what creates access or sends data out needs a browser
  session.

## Alternatives weighed

- **Templates configure assistants only**: the standup and the incident
  companion are a schedule and steps, which instructions alone cannot
  start.
- **Templates with their own triggers and schedules**: a second engine
  beside workflows.
- **A placeholder syntax of its own for parameters** (`${name}`, `<<name>>`):
  two syntaxes in one text for authors; the `params.` name and the time
  of resolution already keep them apart.
- **Only admins apply or write templates**: a boundary the parts'
  operations do not have; the policy narrows where an organization
  wants it.
- **Applying proposes and an owner confirms**: every part is reversible,
  visible and attributed, and the applier could create it by hand.
- **A template stays linked and follows new versions by itself**: it
  would overwrite people's edits, and a release or a colleague's change
  would alter running assistants.
- **Signed template files or a public catalog**: a trust and hosting
  question of its own; a file is checked as any definition.
- **A part of the assistant module**: an import cycle with workflows.
- **Applying in one transaction**: the parts live in five modules, chat and
  identity; undoing in reverse is what their operations allow.
