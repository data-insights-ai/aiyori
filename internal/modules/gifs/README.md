# gifs

The GIF search, a module (`docs/adr/0018-feature-modules.md`): off until
an admin enables a provider with its key, then a search in the
composer's `/gif` that posts the chosen GIF as an image served by the
api (`docs/adr/0013-egress.md` for the way out).

| Path | Holds |
|---|---|
| `*.go` | the domain and `Service`; `Store`, `Provider` and `Sealer` in `gifs.go`; the `/gif` command (`module.SlashCommands`) in `commands.go` |
| `gifstest/` | in-memory `Store` and `Provider` |
| `internal/giphy/` | `Provider` for GIPHY on the egress client's GIF clients |
| `internal/postgres/` | `Store` on the schema `gifs`; migrations, sqlc queries, generated `gen/`, `rights.txt` |
| `internal/httpapi/` | the operations of `api/modules/gifs.yaml` |
| `wire/` | the module's composition root; `wiretest/` builds it on `gifstest` |

- The key is sealed (`SECRETS_KEK`) and never shown again. While search
  is off, and on a demo instance, nothing is called.
- A search sends the provider the text and nothing about the caller.
  Readers load a posted GIF through `Image`, so the provider never learns
  who reads a channel.
