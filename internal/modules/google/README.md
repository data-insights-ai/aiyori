# google

A person's own Google, a module (`docs/adr/0018-feature-modules.md`):
with the Google accounts they connected under Settings → Connectors, they
and their assistant read and write their calendars, Drive, Docs, Sheets,
Slides and Gmail, in their name and with the access they granted. Video
calls and transcripts are the `meetings` module's. It keeps no table of
its own.

| Path | Holds |
|---|---|
| `*.go` | the facade `Service`, errors, ports and types of each area, `Service.Send` for other modules' requests to Google, the assistant tools' specs (`assistanttools.go`) |
| `internal/connections/` | a person's Google accounts as the parts use them, and their renewal |
| `internal/calendar/` | calendars and their tools |
| `internal/drive/` | Drive and its tools |
| `internal/drive/extract/` | a PDF's or Office file's text, read in the `extract-text` role |
| `internal/documents/` | Docs, Sheets and Slides and their tools |
| `internal/mymail/` | the person's Gmail and its tools |
| `internal/googleapi/` | the client of Google on the egress client |
| `internal/httpapi/` | the operations of `api/modules/google.yaml` and the MCP tools |
| `googletest/` | in-memory fakes, and `API` for other modules' tests |
| `wire/` | the composition root: Google as the connectors module's built-in connector, the hourly renewal, the `extract-text` role |

## Ports

- Google accounts are connections of the connectors module's built-in
  connector `google` (docs/explanation/connectors.md). This module reads them only through
  `google.Connections`, never the connectors schema.
- Other modules add scopes to every sign-in with `Service.AskAlso` and
  send requests with `Service.Send`. This module names no module that
  builds on it.

## Rules

- Everything acts in the person's name, through their own account, with
  the access they granted; nothing of it is stored.
- Every writing tool asks the person to confirm unless a trust rule
  lifts it (docs/explanation/trust-rules.md). The MCP server offers the same tools.
- PDFs and Office files are parsed outside the api, in the
  `extract-text` role, since a crafted file can loop or inflate.
