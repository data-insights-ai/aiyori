# scanning

Malware scanning of uploads, a module (`docs/adr/0018-feature-modules.md`):
an admin points Aiyori at a scanner they run or buy, and chat's files
release an upload only once it is checked.

| Path | Holds |
|---|---|
| `*.go` | the domain and `Service`; `Store` and `Scanner` in `scanning.go`; the service implements chat's port `files.Scanner` |
| `scanningtest/` | in-memory `Store` and `Scanner` |
| `internal/icap/` | `Scanner` over ICAP (RFC 3507): a RESPMOD request with the file, on a connection the egress client's scanner dialer opens, TLS for `icaps://` |
| `internal/postgres/` | `Store` on the schema `scanning`; migrations, sqlc queries, generated `gen/`, `rights.txt` |
| `internal/httpapi/` | the operations of `api/modules/scanning.yaml` |
| `wire/` | the module's composition root; `wiretest/` builds it on `scanningtest` |

- Two modes: `off` (a new workspace; uploads are ready once stored) and
  `icap`. The module keeps the settings and speaks to the scanner; the
  state of each file and the queue of scans are chat's
  (`internal/chat/files`), which runs in the api, the role
  that holds the blob store's key.
- The scanner is reached through the egress rules
  (`docs/adr/0013-egress.md`): `icaps://` to a public address or a listed
  internal host, `icap://` without TLS only to a listed one. ICAP takes no
  key, so nothing is sealed.
- A file over `maxSize` is stored and marked `tooLarge`, or refused
  (`overLimit`). A file the scanner cannot check waits, held until it is
  checked or released unscanned after `releaseAfterMinutes`
  (`unreachable`). Files of end-to-end encrypted channels are ciphertext
  and marked `encrypted`.
- Switched off, the module sends no file out, and uploads wait as while
  the scanner is unreachable: the switch is no way around the scan.
- Neither a file nor its name is logged; one line per scan names its id,
  size, time and outcome.
