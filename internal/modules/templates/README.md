# templates

Assistant templates (docs/adr/0039-assistant-templates.md): a template
names, for one use, an assistant and the parts around it, and owns no
engine. What applying creates is an ordinary assistant, membership,
workflow or skill. This release serves the shipped templates, checks a
definition, previews, applies and removes one and keeps what was
applied in its schema `templates` (`templates.applied`); updating an
applied template, written templates and the policy follow.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (`List`, `Get`, `Validate`, `Definition`), its `Ports` (`Workflows`, `Skills`, `Shipped`), the types, the errors (`PartError`) and the event `applied-assistant-template.changed` |
| `internal/definition/` | a definition: its check (`definition.go`, `parameters.go`, `parts.go`), the references and rendering (`references.go`, `render.go`: `Render`, `Examples`, `WithAssistant`), the workflow catalog's field types (`catalog.go`) and the owners' checks of the rendered parts (`owners.go`: `CheckParts`, with its ports) |
| `internal/applying/` | the preview, applying and removing (`preview.go`, `apply.go`, `remove.go`) with their ports to the parts' owners, and the applied templates (`applied.go`) |
| `internal/shipped/` | reads the shipped definitions from YAML and checks their form, their file name and their texts in every language |
| `internal/postgres/` | the store of applied templates and its migrations |
| `internal/httpapi/` | the operations of `api/modules/templates.yaml` (tag `template`) and the personal data (`appliedTemplates`) |
| `definitions/` | the shipped definitions, one YAML file each, named after its id, embedded in the binary |
| `templatestest/` | the store in memory and its contract |
| `wire/` | the module's composition root: the workflows module's service, the assistant module's service (assistants, the skill format and the skills' operations) and chat's membership |

## Applying

- Each part runs its own operation as the applier, in the order
  assistant, membership, workflow, skill, with the applier's rights and,
  with an API key, that operation's scope (`identity.Principal.Doing`):
  `assistant:write` (an existing assistant `assistant:read`),
  `chat:write`, `workflow:write`, `skill:write`. The template adds no
  permission.
- The preview runs every part's check without writing
  (`assistant.Service.CheckNew`, `channels.Service.MayAddMember`,
  `workflows.Service.MayCreate` and `Validate`, the skill check of `assistant.SkillParts`);
  applying runs the preview first and is refused, with nothing created,
  while a part is refused.
- A part that fails after others were created undoes them in reverse:
  a workflow or skill is deleted, a membership taken back, a new
  assistant disabled, as removing an applied template does. A
  membership is taken back only where applying created it
  (`channels.Service.AddNewMember`), by the applier through
  `channels.Service.TakeBackAdd`, which removes no other: an assistant
  that was in the channel before, or was added again since, stays. No
  step acts as the assistant. The answer is a `PartError` with the
  part's operation's status.
- A retried apply with the same Idempotency-Key answers the applied
  template (`x-idempotent: get getAppliedAssistantTemplate`).
- Removing (`remove.go`) runs each part's operation as the caller, the
  last created first, with the same scopes: it deletes the skills and
  workflows applying created, takes back the membership where the
  caller is who added it, and disables a created assistant unless
  `keepAssistant`. A part deleted by hand is gone; when one fails, the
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
  - {kind: assistant, displayName: Standup, instructions: …}
  - {kind: membership, channelId: "{{params.channel}}"}
  - {kind: workflow, scope: channel, channelId: "{{params.channel}}", name: …, definition: {trigger: …, steps: […]}}
  - {kind: skill, files: [{path: SKILL.md, content: …}]}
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
  parameter of its type only as its whole value. A value with `{{` is
  refused. The field types come from `listWorkflowKinds`.
- A workflow part's `channelId` is a `channel` or `channels` parameter;
  with `channels` the workflow is created once per channel. Where the
  workflow names an assistant it holds `{"example": "<label>"}`, which
  the template's assistant fills. No part holds an id of a workspace.
- `validateAssistantTemplate` reports unknown fields, a placeholder
  without parameter, an unused parameter and a parameter of the wrong
  type, then renders the parts with the examples and checks each as its
  owner would: the workflow's definition (`workflows.CheckDefinition`,
  the catalog and the policy), an assistant's name and instructions, a
  skill's format. `TestEveryShippedTemplateIsValid` runs it over every
  shipped definition.
