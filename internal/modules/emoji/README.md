# emoji

Custom emoji: images the workspace uses as emoji, written `:name:` in
messages and reactions. A feature module (ADR 0018) behind a core port:
chat defines `chat.EmojiNames` and asks it whether a reaction's custom
emoji exists; this module implements it and chat never imports it. The
standard emoji stay chat's.

| Path | Holds |
|---|---|
| `*.go` | `Service`: `Has` (chat's port), `List`, `Add`, `Delete`, `Image`, `Import` (for the imports module), the purge (`Purge`, which the wire runs with `module.Every`), `AddedBy` and `EraseVisitor`; the image check (`image.go`); its ports `Store`, `Chat`, `Workspace`, `Audit` |
| `internal/postgres/` | the schema `emoji` (`custom_emoji`) and the api's and work role's rights (`rights.txt`, `rights-work.txt`) |
| `internal/httpapi/` | the four operations (fragment `api/modules/emoji.yaml`, tag `chat`); `Personal`: the export's `customEmoji` |
| `emojitest/` | the in-memory store for the service's and other modules' tests |
| `wire/` | `Module()`: the build with `Ports.EmojiNames` in the api and, as a work of ports alone, in the work role, the purge, and `Offers` (the service the imports module needs); `wire/wiretest` builds it on `emojitest` for the app's routing tests (`featurestest`) |

- The image type is detected from the bytes (`Ports.Detect`), never the
  client's claim. Images live in the api's encrypted blob store and use
  chat's transfer slots (`Uploading`, `OpenBlob`), so emoji and
  attachments share their bounds.
- Every change writes `emoji.changed` on `PublicChannels` in its
  transaction. A deleted emoji's token stays in messages as text.
- The emoji are the workspace's: a person's erasure keeps them.
