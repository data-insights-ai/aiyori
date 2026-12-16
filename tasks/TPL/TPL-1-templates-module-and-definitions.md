---
id: TPL-1
title: The templates module - definitions, rendering and validation
status: open
depends: []
---

ADR 0039. A module `templates` (schema, contract fragment
`api/modules/templates.yaml` and kill switch of that name, `add-module`)
that imports the roots of `assistant`, `workflows` and chat's channels
and membership; none imports it. This ticket brings the definition and
its check; preview and apply are TPL-10. The `document` part comes with
documents in 0.6.0.

Done when:

- A definition (`id`, `version`, title, summary and parameter labels
  per language, parameters, parts) has one JSON Schema; parameters of
  the types `channel`, `channels`, `person`, `people`, `addresses`,
  `text` (with a maximum length), `words`, `timeOfDay`, `weekdays`,
  `timeZone`, `choice` render as ADR 0039's "Rendering" says: only
  `params.` references are replaced, any other reference in a
  `workflow` part stays as written, a value with two opening braces is
  refused, a typed field takes a parameter only as its whole value.
- `validateAssistantTemplate` writes nothing and reports unknown
  fields, a placeholder without parameter, an unused parameter, a wrong
  type in a typed field, and, rendered with the example values, each
  part against its owner (`validateWorkflow`, the skill format, the
  assistant's limits).
- Shipped definitions are YAML in the module's folder `definitions`,
  with texts in English, German and Spanish; a unit test runs
  `validateAssistantTemplate` over each, so a broken one fails
  `make test`, and fails on a deliberately broken test definition.
- `listAssistantTemplates` and `getAssistantTemplate` serve the shipped
  ones; tag `template`, scopes `template:read` and `template:write`;
  they work with an API key and through MCP `call_api`.
- Unit tests for rendering: a `params.` reference in text, a typed
  whole value, a `trigger.x` reference left alone, a value with `{{`
  refused.
- The module has a README; the module graph check passes.
