---
id: TPL-3
title: Updating and removing an applied template
status: open
depends: [TPL-10]
---

ADR 0039, "Applied templates". Nothing updates by itself; an update
runs as the caller with the rights applying needs, and keeps what
people edited.

Done when:

- `previewAppliedAssistantTemplateUpdate` returns each part with its
  state (`same`, `changed`, `edited`, `added`, `removed`, `gone`) by the
  stored content hash, and the text now and after where text changes.
- `updateAppliedAssistantTemplate` writes `changed`, creates `added`,
  removes `removed`, leaves `edited` unless named in `overwrite` and
  `gone` unless named in `restore`; it names the version and skill
  digests its preview showed (409 otherwise). An updated workflow is a
  new version of it.
- `removeAppliedAssistantTemplate` deletes the workflows and skills it
  created that still exist, takes the assistant out of the channels it
  was added to and disables an assistant it created unless
  `keepAssistant`; messages stay, a created channel stays unless
  `archiveChannels` and the caller may archive it; an existing
  assistant is left as it was.
- Audit `assistant_template.updated` and `.removed`; an applied template
  of a person is in their export (`appliedTemplates`) and erased with
  the account; erasing takes the person's id out of every applied row's
  values (ADR 0016).
- Unit tests for each state and for removing with and without the
  flags.
