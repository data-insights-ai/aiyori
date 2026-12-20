---
id: WF-14
title: A person's workflows
status: open
depends: [WF-11]
---

ADR 0037, "Who creates, sees and runs", "Identity", "Billing" and
"Retention" (scope `person`).

Done when:

- Every account creates, changes and reads its own workflows (scope
  `person`); nobody else sees them, admins included; what one posts is
  seen where it is posted.
- A person's workflow acts as the person wherever they may post, and
  every effect is marked as automation on their behalf ("for Ann, by
  workflow X"); it calls only endpoints the person registered and uses
  the person's own connections.
- Its `agent` steps are paid by the personal side; its runs' data
  follows the workspace's default retention; it is part of the person's
  export and is erased with the account.
- The workflows per person limit (50) holds; Settings → Workflows lists
  them and opens the editor (en/de/es); the contract, the mocks and the
  handbook follow; `make lint test` passes; a reviewer's SHIP.
