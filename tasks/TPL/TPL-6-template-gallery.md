---
id: TPL-6
title: Assistants -> Templates in the web app and the handbook
status: open
depends: [TPL-2, TPL-3, TPL-4, TPL-5]
---

ADR 0039, "Web app". Design-system components, texts in English,
German and Spanish, WCAG 2.2 AA, at phone width, mocks of the feature.

Done when:

- **Assistants -> Templates** shows a gallery of shipped, workspace and
  own templates; a template opens with its parameter form beside the
  preview of what will be created, and applies.
- **Applied** lists the applied templates with "Update" (the states and
  texts of the update preview) and "Remove" (with `keepAssistant` and
  `archiveChannels`).
- An assistant's page offers "Save as template"; the gallery "Import",
  each written template "Export" as a file.
- Admins edit the template policy.
- Lists refetch on `assistant-template.changed` and
  `applied-assistant-template.changed`.
- The handbook's assistants page (`docs/how-to/use/assistants.md`) and
  the admins' AI page describe applying, updating, removing, writing and
  the policy; `make docs` passes.
- Component tests on the mocks; a visual check at 320 px.
