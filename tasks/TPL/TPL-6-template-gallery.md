---
id: TPL-6
title: Assistants -> Templates in the web app and the handbook, for the shipped templates
status: open
depends: [TPL-10]
---

ADR 0039, "Web app", in its 0.5.0 form: the shipped templates are
applied and undone. Design-system components, texts in English, German
and Spanish, WCAG 2.2 AA, at phone width, mocks of the feature.

Done when:

- **Assistants -> Templates** shows a gallery of the shipped templates;
  a template opens with its parameter form beside the preview of what
  will be created (`previewAssistantTemplate`), and applies.
- **Applied** lists the applied templates with their parts and undo,
  as TPL-10 offers them.
- Lists refetch on `assistant-template.changed` and
  `applied-assistant-template.changed`.
- The handbook's assistants page (`docs/how-to/use/assistants.md`)
  describes applying and undoing; `make docs` passes.
- Component tests on the mocks; a visual check at 320 px.
- `dev/unfinished.txt` no longer has the templates line.
