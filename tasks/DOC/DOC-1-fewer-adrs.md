---
id: DOC-1
title: About 20 short ADRs instead of 41
status: open
depends: []
---

`docs/adr/README.md` asks for a decision in a few sentences; several
ADRs became specifications (0038: 745 lines). What holds today in detail
belongs in `docs/explanation/` and the code.

Done when:

- One short "Agents" ADR replaces 0005, 0010, 0029, 0030, 0031, 0035
  and 0040; one short "Workflows" ADR replaces 0037 and 0039; both say
  agents and workflows are the two things that act without being a
  person.
- 0012, 0014, 0015, 0017, 0019, 0020, 0023, 0024 and 0038 are product
  features: their detail moves to `docs/explanation/`, and each ADR is
  deleted or cut to its one real decision.
- The remaining ADRs are trimmed to the README's form; the index lists
  them; release plans live in tickets and `CHANGELOG.md`, not ADRs.
- Every reference to a removed ADR in code comments, docs and tests
  points to its successor (a scripted rewrite, run last against main).
- `make docs lint` passes.
