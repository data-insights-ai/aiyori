# templates

Assistant templates (docs/explanation/templates.md): a template
names, for one use, an assistant and the parts around it, and owns no
engine. What applying creates is an ordinary channel, assistant,
membership, data set, workflow, skill or document. The module serves the
shipped templates and those members write, drafts one from an agent,
checks a definition, previews, applies, updates and removes one, and
keeps in its schema `templates` what was applied (`applied`), what was
written (`definitions`) and the admins' `policy`.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` with the gallery (`service.go`), the written templates (`written.go`: who sees, changes and deletes one) and the policy with its limits (`policy.go`), its `Ports` (the parts' `Owners`, `Shipped`, the `Store`, the audit), the types, the errors (`PartError`) and the events `agent-template.changed` and `applied-agent-template.changed` |
| `internal/definition/` | a definition: its check (`definition.go`, `parameters.go`, `parts.go`), the references and rendering (`references.go`, `render.go`: `Render`, `Examples`, `RenderIn` with what applying knows, `WithAssistant`), a channel part (`channels.go`), the parts others name with `as` and the parts per channel (`names.go`: `PlaceOf`, and `KeyOf`, a part's name across versions), a data set and a document part (`documents.go`), the workflow catalog's field types (`catalog.go`) and the owners' checks of the rendered parts (`owners.go`: `CheckParts`, with its ports), and a definition made from what exists (`draft.go`, `cleaning.go`, `paths.go`: the workspace's ids, names and addresses out of its texts) |
| `internal/drafting/` | `draftAgentTemplate`: reads the agent, workflows, data sets, skills and documents as the caller, each with its operation's scope, and refuses what no template can hold |
| `internal/applying/` | the preview, applying, updating and removing (`preview.go` with a part's refusal in `refusal.go` and the request's problems in `values.go`, `apply.go`, `remove.go`, the channel part and its guests in `channel.go`, a data set and a document in `content.go`; updating in `update.go`, the preview with each part's state, `rewrite.go`, `claim.go`, one update at a time, `match.go`, which part is which, `written.go`, a part's content and its hash, and `live.go` and `livecontent.go`, each kind as it is now and its rewriting) with their ports to the parts' owners, and the applied templates (`applied.go`) |
| `internal/shipped/` | reads the shipped definitions from YAML and checks their form, their file name and their texts in every language |
| `internal/postgres/` | the store of applied (`store.go`) and written templates and the policy (`written.go`), and its migrations |
| `internal/httpapi/` | the operations of `api/modules/templates.yaml` (tag `template`; `gallery.go` for the written ones and the policy) and the personal data (`agentTemplates`, `appliedTemplates`) |
| `definitions/` | the shipped definitions, one YAML file each, named after its id, embedded in the binary |
| `templatestest/` | the store in memory and its contracts, a template with a channel part and the owners of data sets and documents for the tests |
| `wire/` | the module's composition root: the workflows, data sets and documents modules' services, the assistant module's service (assistants, the skill format and the skills' operations), chat's channels and labels and identity's invitations |

## Applying

- Each part runs its own operation as the applier, in the order
  channel, assistant, membership, data set, workflow, skill, document, with the applier's rights and,
  with an API key, that operation's scope (`identity.Principal.Doing`):
  `assistant:write` (an existing assistant `assistant:read`),
  `chat:write`, `datasets:write`, `workflow:write`, `skill:write`,
  `documents:write`. The template adds no
  permission.
- The preview runs every part's check without writing
  (`channels.Service.CheckNewChannel` and `CheckNewMembers`,
  `assistant.Service.CheckNew`, `channels.Service.MayAddMember`,
  `workflows.Service.MayCreate`, which also says the name a workflow
  gets, and `Validate`, or
  `ValidateInNewChannel` in a channel applying creates, the skill check of `assistant.SkillParts`,
  `datasets.Service.Check`, `documents.Service.CheckDocument` and
  `CheckSection`);
  applying runs the preview first and is refused, with nothing created,
  while a part is refused.
- A channel part's guests are invited last, by an operation of its own
  (`InviteGuests`, `inviteAppliedAgentTemplateGuests`) that only an
  admin's browser session reaches: an invitation creates access (ADR
  0009), and its link may be in no answer an `Idempotency-Key` replays,
  as applying's is. The row keeps the invitations' ids
  (`Store.AddInvitations`); the addresses are only in the answer to
  applying (`Applied.Uninvited`), never in the row or the audit log. An
  address in several channel parts gets one invitation for all of them,
  as a second revokes the first, and a row's failure is its own outcome,
  so that no link issued beside it is lost.
- A part that fails after others were created undoes them in reverse:
  a channel is archived and renamed so that its name is free
  (`channels.Service.DiscardChannel`), a workflow, skill, data set or document is deleted, a membership taken back, a new
  assistant disabled, as removing an applied template does. A
  membership is taken back only where applying created it
  (`channels.Service.AddNewMember`), by the applier through
  `channels.Service.TakeBackAdd`, which removes no other: an assistant
  that was in the channel before, or was added again since, stays. No
  step acts as the assistant. The answer is a `PartError` with the
  part's operation's status.
- A retried apply with the same Idempotency-Key answers the applied
  template (`x-idempotent: get getAppliedAgentTemplate`).
- Updating (`update.go`, docs/explanation/templates.md, "Applied
  templates") plans the new version as the preview of applying does, with
  the parts that are there in the place of new ones, and reads each as
  the caller. It claims the row first (`Store.Claim`), as removing does, so a second
  update or removal is refused before it does anything. Each write names what it
  replaces, and the part's owner refuses it once that changed: by version
  (`assistant.Service.Update`, `datasets.Service.Update`,
  `workflows.Service.Update`, which also compares the name), by time
  (`documents.Service.Rewrite`), by digest (`assistant.SkillParts`'
  `Replace`) or by name and topic (`channels.Service.UpdateChannel`).
  Undoing writes the old content back the same way, so it never replaces
  what somebody wrote since. `Store.Release` ends the claim and keeps what
  an undo made of a document's time and a data set's hash, so both still
  count as untouched. A part whose
  removal failed stays in the row as `obsolete`.
- A row of 0.6.0 has no part's name and hashes all fields of a part:
  `writtenAs` compares with those too, and its parts are matched in order.
  The next update writes both anew.
- Removing (`remove.go`) runs each part's operation as the caller, the
  last created first, with the same scopes: it deletes the skills and
  workflows applying created, takes back the membership where the
  caller is who added it, and disables a created assistant unless
  `keepAgent`. A created channel stays unless `archiveChannels`. A
  document goes only as applying wrote it
  (`documents.Service.DeleteUntouched`), a data set only while it is
  empty (`datasets.Service.DeleteUnused`) and no document of the template
  stayed. A part deleted by hand is gone; one not found while the caller
  does not read its channel (`AppliedPart.ChannelID`), or that is another
  person's own workflow (`workflows.Service.Exists`), stops the removal,
  as it is or may be still there; such a workflow is looked for before
  anything is removed. When one fails, the
  ones before it stay removed and so does the applied template, and
  removing again goes on from there.

## A definition

```yaml
id: daily-standup        # lowercase letters, digits and single hyphens
version: 1               # rises with every change
texts:                   # en, de, es; a shipped one has all three
  en: {title: …, summary: …, parameters: {channel: Channel of the standup}}
parameters:
  - {name: channel, type: channel, example: Team channel}
  - {name: questions, type: text, maxLength: 2000, example: …}
parts:
  - {kind: channel, as: room, channelKind: private, name: "{{params.project}}", topic: …, labels: […], members: "{{params.team}}", guests: "{{params.guests}}"}
  - {kind: agent, displayName: Standup, instructions: …}
  - {kind: membership, channelId: "{{params.channel}}"}
  - {kind: workflow, scope: channel, channelId: "{{params.channel}}", name: …, definition: {trigger: …, steps: […]}}
  - {kind: dataset, as: figures, channelId: "{{params.channel}}", name: …, keyColumn: time, columns: [{name: time, type: time}]}
  - {kind: skill, files: [{path: SKILL.md, content: …}]}
  - {kind: document, channelId: "{{params.channel}}", title: …, markdown: …}   # or section: purpose
```

- Parameter types: `channel`, `channels`, `person`, `people`,
  `addresses`, `text` (with `maxLength`), `words`, `timeOfDay`,
  `weekdays`, `timeZone`, `choice` (with `values`). An example where a
  channel or a person goes is a neutral label, never one of a workspace.
- `{{params.<name>}}` is replaced when applying, nothing else: a run's
  reference (`{{trigger.x}}`, `{{steps.<id>.x}}`) in a workflow part
  reaches `createWorkflow` as written. In a text field a `text`,
  `choice`, `timeOfDay` or `timeZone` parameter is put in as text; a
  field of a place, a person, a time, weekdays, words or a choice takes a
  parameter of its type only as its whole value. A workflow's `name` and
  the text of its steps also take a `channel`, put in as its name
  (`definition.Known`). A value with `{{` is
  refused. The field types come from `listWorkflowKinds`.
- A channel part's `members` are a `people` parameter or a list of
  `person` parameters, its `guests` an `addresses` parameter, its
  `labels` names of the workspace's labels or a `words` parameter. `as`
  names the channel for the other parts, which write `{{params.<as>}}`
  as their `channelId`, wherever the channel part is in the list.
- A workflow part's `channelId` is a `channel` or `channels` parameter,
  or a channel part's `as`;
  with `channels` the workflow is created once per channel, and the
  parameter is that channel throughout the part. A workflow of scope
  `person` has no `channelId`. One that fills a data set is created
  disabled. Where the
  workflow names an assistant it holds `{"example": "<label>"}`, which
  the template's assistant fills; the agent part's `as` names the
  applier's direct conversation with it. No part holds an id of a workspace.
- `validateAgentTemplate` reports unknown fields, a placeholder
  without parameter, an unused parameter and a parameter of the wrong
  type, then renders the parts with the examples and checks each as its
  owner would: the workflow's definition (`workflows.CheckDefinition`,
  the catalog and the policy), an assistant's name and instructions, a
  skill's format. `TestEveryShippedTemplateIsValid` runs it over every
  shipped definition.
