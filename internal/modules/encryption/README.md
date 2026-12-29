# encryption

The server's side of end-to-end encrypted channels
(`docs/adr/0006-end-to-end-encryption.md`): the MLS (RFC 9420) delivery
and authentication service. The browser does all cryptography; the module
keeps what it hands over as opaque bytes and reads of MLS only the
cleartext framing of commits and GroupInfo (`internal/mlsgroups/framing.go`). The
messages themselves are chat's: a sealed message is a chat message whose
version holds the ciphertext (`chat.Sealed`).

| Path | Holds |
|---|---|
| `*.go` | the root: the errors, the realtime events (`encryption.committed`, `encryption.welcomed`, `encryption.devices_changed`, `encryption.keys_changed`), the ports `Chats` and `Audit`, and the checks the parts share (`Member`, `Bytes`) |
| `internal/account/` | a person's identity key (public half) and key backup: the backup key wrapped by the recovery code and by passkeys' PRF output, of a generation, and the backup's encrypted entries, each kept once per generation by its dedupe key |
| `internal/devices/` | devices, each with its MLS signature key certified by its owner's identity key and, once removed, the identity key's revocation; their KeyPackages, one of them the last resort |
| `internal/mlsgroups/` | each encrypted channel's group: its generation, the epoch, the commits in order, the GroupInfo, the seats (which devices are in it), the welcomes, the skipped commits; the framing check of commits; skip and reset; `Admits`, chat's `Epochs` port; `SeatKey`, chat's `SeatKeys` port |
| `internal/postgres/` | one store on the schema `encryption` for the three parts; migrations, the api login's rights (`rights.txt`), sqlc queries, generated `gen/` |
| `internal/httpapi/` | the operations of `api/modules/encryption.yaml` (tag `encryption`) and the module's personal data (`Personal`: `encryption`, `StageData`) |
| `encryptiontest/` | the stores in memory and `Harness`, the parts on the real chat service |
| `wire/` | the composition root: the parts in the api, the groups part as chat's `Epochs`; `wire/wiretest` builds it on `encryptiontest` |

- Only a commit from the group's current epoch wins (409 otherwise), and
  chat stores a sealed message only in the current epoch and while no
  removed member's device sits in the group (`Admits`).
- A group that cannot go on is rolled back when enough members report a
  commit (skips) or replaced by a member's reset; both are rate-limited
  and audited.
- The server's checks of membership, certificates and revocations are
  not what members rely on: their browsers check each commit again
  (`docs/explanation/encryption.md`).
- Setting up or resetting keys, renewing the recovery code and changing
  passkeys need a browser session (ADR 0009); everything else works with
  a key of the scope `encryption:*`. No key or backup entry is ever
  audited or exported.

`Chats` (`Channel`, `MemberIDs`) is answered by the chat service; the
module reads no other schema.
