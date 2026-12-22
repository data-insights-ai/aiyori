---
id: TPL-11
title: The gallery's workspace and own templates, update, remove and policy
status: open
depends: [TPL-6, TPL-2, TPL-3, TPL-4, TPL-5]
---

docs/explanation/templates.md, "Web app", the part after 0.5.0. Same rules as TPL-6.

Done when:

- The gallery shows workspace and own templates beside the shipped
  ones.
- **Applied** offers "Update" (the states and texts of the update
  preview) and "Remove" (with `keepAssistant` and `archiveChannels`).
- An assistant's page offers "Save as template"; the gallery "Import",
  each written template "Export" as a file.
- Admins edit the template policy.
- The handbook's assistants page and the admins' AI page describe
  updating, removing, writing and the policy; `make docs` passes.
- Component tests on the mocks; a visual check at 320 px.
