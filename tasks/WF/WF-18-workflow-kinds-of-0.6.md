---
id: WF-18
title: The step document and the document's upkeep
status: open
depends: [CDOC-5, CDOC-7]
---

`docs/explanation/workflows.md` ("Definition", "Templates and the
channel document") and `docs/explanation/documents-and-polls.md`
("Upkeep"). The engine lacks what edits documents.

Done when:

- The step `document`, in the catalog with its schema and in the builder.
- Upkeep is a built-in workflow (`quiet`, then one `agent` step of the
  run kind `upkeep`) that a channel's owners switch on in its list of
  workflows; the module brings the live block `recent`, which shows its
  digest (`getChannelDigest`).
- Texts en/de/es; `make lint test` passes.
