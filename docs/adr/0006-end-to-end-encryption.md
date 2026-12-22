# 0006 End-to-end encrypted channels

## Context

Some conversations (HR, legal, incidents) should be hidden from the
server's operator. Search, previews, export and assistants read message
text on the server; if each reads it its own way, encryption means
finding and changing every reader.

## Decision

- A private channel may be created encrypted (workspace setting
  `encryptedChannels`) and never changes. Encryption is MLS (RFC 9420,
  ciphersuite 0x0001) done by ts-mls in a browser Web Worker; the
  `encryption` module is only the delivery and authentication service
  and sees ciphertext and metadata.
- **The server is not trusted with membership.** It may withhold,
  delay and see who talks when, but each member's browser decides trust
  (identity keys pinned on first use, devices certified by them) and who
  is in the group (only a member's explicit add).
- **Text is read only through chat's `BodyReader`**, which refuses
  encrypted channels, so previews, notifications, export, search and
  assistants never see it. What needs the server's reading is not
  offered there; polls and documents are done by members' devices.
- Recovery is a key backup wrapped under a dedicated passkey's PRF and a
  recovery code; nobody else, no admin, recovers. A device reads only
  what came after it joined, a person's new device their own backup.

How it works: [End-to-end encryption](../explanation/encryption.md).

## Consequences

- Every new reader of text goes through `BodyReader` or chat's checked
  reads and is switched off for encrypted channels.
- The server can withhold a reset's new key and revocations; members
  compare fingerprints and read the channel's log.
- Adding a person takes two steps: membership, then a member's add.

## Alternatives

- **Signal with sender keys**: scales worse with membership changes.
- **OpenMLS or mls-rs in WebAssembly**: no maintained browser package.
- **The server deciding membership, or history from other members**:
  whoever holds the server adds devices; old secrets break forward
  secrecy.
