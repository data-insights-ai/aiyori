# templates

Assistant templates (docs/adr/0039-assistant-templates.md): a template
names, for one use, an assistant and the parts around it, and owns no
engine. What applying creates is an ordinary assistant, membership,
workflow or skill. This release serves the shipped templates and checks
a definition; preview and apply, written templates and the policy follow.
The module keeps no table yet.

| Path | Holds |
|---|---|
| `*.go` | the root: `Service` (`List`, `Get`, `Validate`), its `Ports` (`Workflows`, `Skills`, `Shipped`), the types and errors |
| `internal/definition/` | a definition: its check (`definition.go`, `parameters.go`, `parts.go`), the references and rendering (`references.go`: `Render`, `Examples`), the workflow catalog's field types (`catalog.go`) and the owners' checks of the rendered parts (`owners.go`: `CheckParts`, with its ports) |
| `internal/shipped/` | reads the shipped definitions from YAML and checks their form, their file name and their texts in every language |
| `internal/httpapi/` | the operations of `api/modules/templates.yaml` (tag `template`) |
| `definitions/` | the shipped definitions, one YAML file each, named after its id, embedded in the binary |
| `wire/` | the module's composition root: the workflows module's service and the assistant module's skill format, which both offer (`Needs`) |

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
