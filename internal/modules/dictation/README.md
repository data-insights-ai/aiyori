# dictation

Dictation in the message field, a module (`docs/adr/0018-feature-modules.md`):
an admin chooses how speech becomes text, and the composer's microphone
follows.

| Path | Holds |
|---|---|
| `*.go` | the domain and `Service`; `Store`, `Transcriber`, `Sealer` and `Limiter` in `dictation.go`; the recording's container from its bytes in `audio.go` |
| `dictationtest/` | in-memory `Store`, `Transcriber` and `Limiter` |
| `internal/openai/` | `Transcriber` for the OpenAI-compatible request (`POST {base}/audio/transcriptions`, multipart `file`, `model`, `language`), on the egress client's transcription client |
| `internal/postgres/` | `Store` on the schema `dictation`; migrations, sqlc queries, generated `gen/`, `rights.txt` |
| `internal/httpapi/` | the operations of `api/modules/dictation.yaml` |
| `wire/` | the module's composition root; `wiretest/` builds it on `dictationtest` |

- Three modes: `off`, `browser` (the browser's own speech recognition;
  the server takes no part) and `service` (the browser records,
  `Transcribe` sends the recording to the service an admin set). The web
  app never offers dictation in an end-to-end encrypted channel.
- The service's key is sealed (`SECRETS_KEK`) and never shown again; the
  service is reached through the egress guard (`docs/adr/0013-egress.md`).
- Neither the recording nor its text is kept or logged.
