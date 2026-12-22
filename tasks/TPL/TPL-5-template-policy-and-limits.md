---
id: TPL-5
title: The template policy and its limits
status: open
depends: [TPL-4, TPL-10]
---

docs/explanation/templates.md, "Policy and limits": open by default, admins narrow.

Done when:

- `getAssistantTemplatePolicy` and `setAssistantTemplatePolicy`
  (`template:admin-read`, `template:admin-write`) narrow who may apply,
  who may write `person` and `workspace` templates and which shipped
  templates the gallery offers; an update names the version it read.
- The policy holds the limits, each a default an admin changes: 50
  written templates per person, 500 in the workspace, 256 KiB and 30
  parts per definition, 10 channels in a `channels` parameter; each is
  refused past its value with the field named.
- Audit `assistant_template_policy.updated`.
- Unit tests for each narrowing and each limit at its value and one
  past it.
