---
id: TPL-12
title: Templates with documents, the incident companion and the weekly digest
status: open
depends: [TPL-2, WF-18, CDOC-6]
---

`docs/explanation/templates.md` ("Shipped templates"). Planned for
0.6.0.

Done when:

- The part `document` (a new document, or text for an empty section of
  the channel's document) is applied, previewed, updated and removed
  like every part.
- Support triage and Onboarding buddy draw on the channel's document;
  Onboarding buddy writes the channel's purpose when its section is
  empty.
- Incident companion, Weekly digest and Dashboard (a document with a data
  set and the workflow that fills it) are shipped in en/de/es and pass
  `validateAgentTemplate` in `make test`.
