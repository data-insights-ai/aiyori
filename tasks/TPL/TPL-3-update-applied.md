---
id: TPL-3
title: Updating an applied template
status: open
depends: [TPL-10]
---

docs/explanation/templates.md, "Applied templates". Nothing updates by itself; an update
runs as the caller with the rights applying needs, and keeps what
people edited. Removing an applied template is done
(`removeAppliedAgentTemplate`). The hash of a `channel`
part leaves out its guests, whose addresses are not kept.

Done when:

- `previewAppliedAssistantTemplateUpdate` returns each part with its
  state (`same`, `changed`, `edited`, `added`, `removed`, `gone`) by the
  stored content hash, and the text now and after where text changes.
- `updateAppliedAssistantTemplate` writes `changed`, creates `added`,
  removes `removed`, leaves `edited` unless named in `overwrite` and
  `gone` unless named in `restore`; it names the version and skill
  digests its preview showed (409 otherwise). An updated workflow is a
  new version of it. A membership it creates or removes goes through
  chat's `AddNewMember` and `TakeBackAdd`, as applying's does.
- Audit `assistant_template.updated`; erasing an account takes the
  person's id out of every applied row's values (ADR 0016), beside what
  it does already (deletes the rows the person owns, forgets them as
  applier).
- Unit tests for each state.
