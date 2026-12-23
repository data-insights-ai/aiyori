---
id: WF-18
title: The workflow kinds of 0.6.0 and the document's upkeep
status: open
depends: [CDOC-7]
---

`docs/explanation/workflows.md` ("Definition", "Templates and the
channel document") and `docs/explanation/documents-and-polls.md`
("Upkeep"). The engine of 0.5.0 lacks the kinds that wait on people's
activity, on documents and on other workflows.

Done when:

- Triggers `quiet` (with `quietMinutes`, `minMessages`,
  `maxWaitMinutes`), `form` and `poll`; steps `document`, `connector`
  (a writing one a standing yes under the trust policy, confirmed once
  in a browser session), `repeat` and `start`, each in the catalog with
  its schema and in the builder.
- Upkeep is a built-in workflow (`quiet`, then one `agent` step of the
  run kind `upkeep`) that a channel's owners switch on in its list of
  workflows; the module brings the live block `recent`, which shows its
  digest (`getChannelDigest`).
- Texts en/de/es; `make lint test` passes.
