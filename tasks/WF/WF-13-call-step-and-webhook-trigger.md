---
id: WF-13
title: The call step, the webhook trigger and the new post options
status: open
depends: [WF-11]
---

ADR 0037, "Triggers", "Steps" and "Autonomy" (`call`). A workflow hears
an outside system and calls one; `integrations` keeps the secrets, the
signing, the egress guard and the delivery log for it (ADR 0037,
Consequences: a webhook kind and an endpoint kind for workflows).

Done when:

- Trigger `webhook`: the workflow's own URL with a secret token (stored
  as SHA-256, shown once, rotatable); `integrations` takes the POST and
  emits `webhook.received`, keeping the body for the run; the body's
  JSON fields are values of the run, as text, never targets.
- Step `call`: a signed request to the URL written in the step, with the
  workflow's signing secret (derived from `INTEGRATION_KEY`, the
  workflow's id and a stored generation that rotating counts up) and,
  if the receiver wants one, a bearer token sealed to that URL; a body
  of fields, or the trigger's event in today's outgoing webhook and
  slash command payload. A host admins listed as internal only from a
  workflow an admin owns or a workspace workflow. Retries as deliveries
  do; the step waits for the delivery without a process. Its standing
  yes is given in a browser session.
- A person's own workflow (scope person, WF-14) calls only endpoints the
  person registered, and a later `connector` step uses only the
  person's own connections (ADR 0037, "Autonomy").
- `post` for the person who started the run alone (a private command's
  answer), and with the message a `webhook` trigger's body describes in
  today's incoming webhook payload; the answers to its buttons and form
  go to a URL written in the step, sent as a `call` sends.
- The catalog, the contract, the editor (en/de/es), the mocks and the
  handbook follow; `make lint test` passes; a reviewer's SHIP
  (security-relevant).
