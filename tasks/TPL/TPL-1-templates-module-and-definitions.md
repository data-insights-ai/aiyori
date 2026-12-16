---
id: TPL-1
title: The templates module - definitions, preview and apply
status: open
depends: []
---

ADR 0039. A module `templates` (schema, contract fragment
`api/modules/templates.yaml` and kill switch of that name, `add-module`)
that imports the roots of `assistant`, `workflows` and chat's channels
and membership; none imports it. A template owns no engine: applying
runs each part's operation as the applier, and what was applied is an
ordinary assistant, membership, workflow or skill. The `channel` part is
TPL-2, the `document` part comes with documents in 0.6.0.

Done when:

- A definition (`id`, `version`, title, summary and parameter labels
  per language, parameters, parts) has one JSON Schema; parameters of
  the types `channel`, `channels`, `person`, `people`, `text`, `words`,
  `timeOfDay`, `weekdays`, `timeZone`, `choice` render as ADR 0039's
  "Rendering" says: only `params.` references are replaced, a value with
  two opening braces is refused, a typed field takes a parameter only as
  its whole value.
- Shipped definitions are YAML in the module's folder `definitions`,
  with texts in English, German and Spanish; a unit test runs
  `validateAssistantTemplate` over each, so a broken one fails
  `make test`.
- `validateAssistantTemplate` reports unknown fields, a placeholder
  without parameter, an unused parameter, a wrong type in a typed field,
  and each rendered part against its owner (`validateWorkflow`, the
  skill format, the assistant's limits).
- `previewAssistantTemplate` writes nothing and returns each part
  rendered, who pays each assistant step, whether the provider's key is
  in place, each skill's files and whether applying approves it, and a
  part's refusal.
- `applyAssistantTemplate` runs the parts `assistant`, `membership`,
  `workflow` and `skill` in that order with the applier's rights and
  scopes; it names the template version and skill digests the preview
  showed (409 otherwise), is refused while a part is refused, and undoes
  created parts in reverse when one fails. A workflow is created
  enabled.
- Applying stores `templates.applied` (template id, source, version,
  values, applier, owner, per part kind, id and content hash);
  `listAppliedAssistantTemplates` and `getAppliedAssistantTemplate`
  read it.
- `listAssistantTemplates` and `getAssistantTemplate` serve the shipped
  ones; tag `template`, scopes `template:read`, `template:write`; all
  work with an API key and through MCP `call_api`.
- Audit by identifiers (`assistant_template.applied`), events
  `assistant-template.changed` and `applied-assistant-template.changed`;
  the module has a README.
