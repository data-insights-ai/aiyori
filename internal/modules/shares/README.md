# shares

Shared channels, a module (`docs/adr/0018-feature-modules.md`,
`docs/explanation/shared-channels.md`): a channel here
linked with one at another Aiyori, whose messages each side relays to the
other, signed, through the egress client. It owns the schema `shares`.

| Path | Holds |
|---|---|
| `*.go` | the domain and `Service`; ports in `ports.go`; what is relayed in `relay.go`, its delivery in `deliver.go`; protocol versions in `versions.go` |
| `sharestest/` | in-memory `Store`, `People` and `Workspace` |
| `internal/postgres/` | `Store` on the schema `shares`; migrations, queries, `gen/`, `rights.txt` |
| `internal/httpapi/` | the operations of `api/modules/shares.yaml`, the endpoint of the other side's connection and events, a person's data |
| `wire/` | the composition root; `wiretest/` builds it on `sharestest` |

## Rules

- Not in direct or end-to-end encrypted conversations.
- Each side posts the other's messages as the share's service account,
  through chat's checks, with their origin, so each is applied once and
  never sent back. Received mentions are escaped.
- Sending is a queue (`shares.deliveries`); receiving checks the
  signature first and takes each event once (`shares.receipts`).
- Files, reactions and pins stay on each side.
- Two sides of different releases keep sharing (ADR 0033). Each stores
  the `protocolVersion` the other named; an event goes out only when the
  version both speak knows its type (`eventVersions`), else it waits.
- A receiver ignores members and event types it does not know,
  answering 2xx. A new event type or meaning raises the version.
  `testdata/events-v0.1.json` freezes what the previous minor sends;
  `TestEventsOfThePreviousMinorStillApply` replays it.
