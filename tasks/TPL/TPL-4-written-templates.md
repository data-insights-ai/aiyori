---
id: TPL-4
title: Written templates, save as template, export and import
status: open
depends: [TPL-1]
---

docs/explanation/templates.md, "Shipped and written templates". Every member (no guest)
writes templates of scope `person` or `workspace`; a team hands a setup
that works to the next one as a file.

Done when:

- `createAssistantTemplate`, `updateAssistantTemplate` (names the
  version it changes, 409 otherwise) and `deleteAssistantTemplate`
  store definitions in `templates.definitions` with at least one
  language. A `person` template is seen only by its author, a
  `workspace` one by everyone with its author's name; admins change
  others' (`template:admin-write`).
- `draftAssistantTemplate` takes an assistant and the workflows and
  skills the caller names and may read, and returns a definition
  without storing it: each channel, person and time is a parameter; a
  time keeps its value as example, a channel, person or address gets a
  neutral placeholder marked as an example, so no id, name or address
  of the workspace stays.
- Export is `getAssistantTemplate`, import `createAssistantTemplate`
  with the file's content, checked like any definition.
- A written template is its author's personal data
  (`assistantTemplates`): erasure deletes `person` templates and takes
  the name off `workspace` ones.
- Audit `assistant_template.created`, `.changed`, `.deleted`;
  `assistant-template.changed` to everyone for a `workspace` template,
  to the author for a `person` one.
- Unit tests: a draft holds none of the workspace's ids or names; a
  guest is refused.
