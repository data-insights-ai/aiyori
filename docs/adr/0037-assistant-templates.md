# 0037 Assistant templates

## Context

A new workspace has channels and an AI key, and no assistant that does
anything by itself. Setting one up takes an assistant with a model and
instructions, a place it is a member of, something that starts it and,
for some uses, a skill: four screens and knowledge of each. Teams should
see within minutes what Aiyori does beyond a chat.

What starts an assistant without a mention is today a channel's event
rule or a person's recurring task (ADR 0005, ADR 0010). Workflows
generalize both: a trigger (schedule, message, form, webhook, new
member) and steps (assistant, a person's approval, webhook, post a
message, create an action item), also across channels. That is the
workflows ADR's decision. This ADR decides what a template is beside
them.

## Decision

### A template is a bundle and owns no engine

A **template** is a definition that names, for one use, an assistant
and the **parts** that equip and start it:

| Part | Is | Created through |
|---|---|---|
| `assistant` | the account with model and instructions, or an existing one | `createAssistant` |
| `membership` | the assistant as a member of each chosen channel | `addChannelMember` |
| `workflow` | what starts it and what happens then | the workflows' create operation |
| `skill` | an Agent Skills folder bound to the assistant | `createSkill`, `approveSkill` |

Triggers, schedules, waiting, retries and steps belong to workflows.
A template holds none of them: its `workflow` part is a workflow
definition with placeholders, and once applied it is an ordinary
workflow that people list, edit, pause and remove where every other
workflow is. The same holds for the assistant and the skill. A template
adds no table that a run reads and no code path a run takes; removing
the templates module changes no behaviour of what was applied.

A template never contains what lets an assistant do more on its own or
spends other people's money: no trust rule or other hook (ADR 0031), no
connector sign-in, no AI key, no billing or trust policy, no observe
mode. A test refuses a definition with any other part than the four
above.

### Definition

One YAML file per template, embedded in the binary
(`internal/modules/templates/definitions/<id>.yaml`): `id`, `version`
(a whole number that rises with every change of a part), title, summary
and parameter labels in English, German and Spanish, the parameters,
and the parts. Instructions are written in English and tell the
assistant to answer in the conversation's language.

A parameter has a name and a type: `channel`, `channels` (at most 10),
`text` (with a maximum length), `words`, `timeOfDay`, `weekday`,
`timeZone`, `person`, `choice`. A value is put into a part as plain
text at `{{name}}`; a definition has no conditions or loops beyond "one
part per chosen channel". Text values are the applier's own words in
their own assistant's instructions; identifiers are checked by the
operation that receives them.

A unit test loads every definition and fails on an unknown field, a
placeholder without parameter, a parameter nobody uses, a missing
language, or a part that, rendered with the definition's example
values, the owning service's validation refuses. A broken template
therefore fails `make test`.

Templates ship with a release. Templates written by an organization
are not part of this decision.

### Starter set

| Template | Assistant | Workflows | Skill |
|---|---|---|---|
| Daily standup | Standup | schedule on workdays: post the questions in the channel; schedule later the same day: assistant summarizes the thread's answers and blockers | |
| Incident companion | Incident | form or message with the chosen words: assistant writes the timeline from the thread; schedule while the incident is open: status update; on closing: postmortem draft | `postmortem`, the outline of `docs/reference/postmortem-template.md` |
| Support triage | Triage | message in the channel: assistant classifies, names who takes it, suggests an answer from the record; optional step: create an action item | |
| Onboarding buddy | Buddy | new member: assistant welcomes them with the channel's document and record and answers their questions in that thread | |
| Weekly digest | Digest | schedule weekly: assistant reads the chosen channels as the person and sends them decisions, action items and risks | |

### Who applies what

Applying runs each part's existing operation as the applier, in the
order of the table above. A template has no permission of its own: the
applier needs, for each part, the right and, with an API key, the scope
that part's operation asks for.

| Applier | Assistant | Where |
|---|---|---|
| An admin | a new one of the organization, or an existing one | every channel they may manage workflows in |
| A channel's owner | an existing one of the organization, or their own | that channel |
| A person | their own | their direct conversation with it, and channels they read, as the workflows allow a person |

With an existing assistant the template leaves its instructions alone;
what the use needs is in the workflow's assistant step. A new assistant
gets the template's instructions.

`previewAssistantTemplate` takes the same input as applying, writes
nothing and returns each part as it would be created, with the rendered
texts, which side of the billing policy pays its runs, and for each
part the applier may not create the operation's refusal. Applying
refuses when the preview holds a refusal. A part that fails after
others were created undoes those, in reverse, and the answer names the
part.

Billing is unchanged: `billing.ResolvePayer` decides for each run by
its trigger and place (ADR 0005). The preview shows the payer side and
whether a key of the chosen provider is in place.

### Applied templates

Applying stores one row, `templates.applied`: template id, version,
parameter values, the applier, the owner (the organization or a
person), and for each part its kind, the id of what was created and a
hash of the content as written. It is the record for updating and
removing, read by no run.

**Updating.** When the binary holds a newer version,
`previewAppliedAssistantTemplateUpdate` returns each part with one
state and, where text changes, the text now and the text after:

| State | Means | The update |
|---|---|---|
| `same` | the new version writes what is there | leaves it |
| `changed` | the template changed it, the content is still as written | writes the new content |
| `edited` | someone changed the content since it was written | leaves it, unless the request names the part in `overwrite` |
| `added`, `removed` | the new version has a part more or less | creates or removes it |
| `gone` | someone removed it | leaves it gone, unless named in `restore` |

Nothing updates on its own, not on a release either. The update runs as
the caller, who needs the same rights as for applying.

**Removing** deletes the workflows and skills the template created that
still exist, takes the assistant out of the channels it was added to
and disables an assistant the template created. Messages stay. An
existing assistant is left as it was.

An applied template of a person's own assistant is their personal data
(export field `appliedTemplates`, erased with the account, ADR 0016);
one of the organization keeps its row and loses the applier's id.

### Operations, audit, realtime

All under the tag `assistant`, usable with an API key and through MCP
(ADR 0009): `listAssistantTemplates`, `previewAssistantTemplate`,
`applyAssistantTemplate`, `listAppliedAssistantTemplates`,
`getAppliedAssistantTemplate`, `previewAppliedAssistantTemplateUpdate`,
`updateAppliedAssistantTemplate`, `removeAppliedAssistantTemplate`.
None needs a browser session, because no part creates access.

Each part's operation writes its own audit entry as today. On top:
`assistant_template.applied`, `assistant_template.updated` and
`assistant_template.removed`, with the template's id and version, the
assistant and the ids of the parts, never a parameter's text.

`applied_template.updated` goes to the owner's topic, for the
organization's to the admins' topic; the browser refetches the list.

### Module

`internal/modules/templates` with the schema `templates`, a kill switch
and the fragment `api/modules/templates.yaml`. It calls the root
services of `assistant` and `workflows` and chat's membership, and
reads no other schema (ADR 0018). It is not a part of `assistant`:
workflows call assistants, so `assistant` cannot call workflows back.

## Consequences

- Scheduling and triggers exist once, in workflows. A template that
  needs a trigger workflows lack waits for workflows to get it.
- What a template creates is limited by the existing bounds (workflows
  per channel, tasks per person, skill size), not by bounds of its own.
- An edit to an applied workflow is kept across template versions, at
  the price of a row and a hash per part.
- The starter set depends on workflows; without them only definitions
  on event rules and personal tasks are possible, which cannot post
  into a channel on a schedule.

## Alternatives

- **Templates configure assistants only**: the standup and the incident
  companion are a schedule and steps, which instructions alone cannot
  start.
- **Templates with their own triggers and schedules**: a second engine
  beside workflows and event rules.
- **A template stays linked and follows new versions by itself**: it
  would overwrite people's edits, and a release would change running
  assistants.
- **Definitions in the database, written by admins**: needs an editor,
  sharing and review; postponed until the shipped set shows what is
  missing.
- **A part of the assistant module**: an import cycle with workflows.
- **Applying in one transaction**: assistant creation already spans
  identity and the module without one; undoing in reverse is what the
  operations allow.
