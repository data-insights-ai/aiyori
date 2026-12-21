# previews

Link previews (docs/explanation/shared-channels.md): the title, description and site name of the
pages the first links of a message lead to, fetched by the server and
shown with the message as text, never an image. A feature module (ADR
0018) behind the core port `chat.Previews`: it hears message changes
through the outbox relay (`module.Provides.Hears`), and chat never
imports it.

| Path | Holds |
|---|---|
| `*.go` | `Service`: `Of` (chat's port), `Changed` and `Deleted` (the message hooks, `changes.go`), `Remove`, the worker (`Run`, `Drain`); which links get a preview (`links.go`, `secrets.go`); its ports `Store`, `Fetcher`, `Chat`, `Workspace`, `People` |
| `internal/page/` | the `Fetcher`: one GET, at most 3 checked redirects, through the egress client the core hands it (`Core.PreviewClient`), the page's head read for its preview |
| `internal/postgres/` | the schema `previews` (`links`) and the api login's rights (`rights.txt`) |
| `internal/httpapi/` | `removeLinkPreview` (fragment `api/modules/previews.yaml`, tag `chat`); `Personal`: none kept |
| `previewstest/` | the in-memory store for the service's tests |
| `wire/` | `Module()`: the build, its `Provides` with the operations, `Personal`, and outside demo mode `Ports.Previews`, the `Hears` of chat's message events and the worker |

- The module reads a message's text only through `chat.Service.Bodies`,
  which gives nothing of an end-to-end encrypted channel. It skips an
  assistant's answer, whose links could carry out what the assistant
  read, and links that look like they carry a token (`secretLink`).
- Three switches stop previews of new links: the workspace's
  (`identity.Workspace.LinkPreviews`), the channel's
  (`chat.Channel.LinkPreviews`, through `chat.Service.LinkSource`) and
  the author's (`identity.Preferences.PreviewMyLinks`, through
  `people.Service.LinkPreviewsOf`). Chat records them with each post and
  edit (`chat.Message.NoPreviews`); a relayed copy takes its origin's,
  which the shares module sends. A
  link stored while one is off is stored as failed and never fetched,
  even once it is on again; the worker reads them again before each
  fetch, and fetches nothing while it cannot read them. Previews already
  there stay.
- Hearing a change is at least once and may come late; the latest text
  wins, so a change told twice is harmless.
- Pages are fetched through the egress client (`Core.PreviewClient`). On
  a demo instance nothing is fetched.
