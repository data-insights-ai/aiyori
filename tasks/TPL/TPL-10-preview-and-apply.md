---
id: TPL-10
title: Preview and apply a template, with undo and the applied row
status: open
depends: [TPL-1]
---

ADR 0039, "Applying" and "Applied templates". A template owns no
engine: applying runs each part's operation as the applier, with the
applier's rights and, with an API key, each operation's scope; what
was applied is an ordinary assistant, membership, workflow or skill.
The `channel` part is TPL-2.

Done when:

- `previewAssistantTemplate` takes the same input as applying, writes
  nothing and returns each part rendered, who pays each assistant step
  (from `validateWorkflow`), whether a key of the chosen provider is in
  place, each skill's files and whether applying approves it, and for
  a part the applier may not create the operation's refusal.
- `applyAssistantTemplate` runs the parts `assistant`, `membership`,
  `workflow` and `skill` in that order. It names the template version
  and skill digests the preview showed (409 otherwise), is refused
  while a part is refused, and undoes the created parts in reverse when
  one fails, naming it in the answer. A workflow is created enabled; an
  existing assistant keeps its instructions; a skill is approved only
  where `approveSkill` would let the applier approve it by hand.
- Applying stores `templates.applied` (template id, source, version,
  values, applier, owner, per part its kind, id and content hash);
  `listAppliedAssistantTemplates` and `getAppliedAssistantTemplate`
  read it.
- Audit by identifiers (`assistant_template.applied`) beside each
  part's own entry; `applied-assistant-template.changed` to the owner,
  or the admins.
- Unit tests: a part the applier may not create refuses the whole apply
  with nothing created; a failing third part undoes the first two; an
  API key without a part's scope is refused; a template changed since
  the preview is 409.
