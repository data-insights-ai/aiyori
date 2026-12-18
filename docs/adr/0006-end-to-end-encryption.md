# 0006 End-to-end encrypted channels

## Context

Some conversations (HR, legal, incidents) should be hidden from the
server's operator. Search, previews, export and assistants read message
text on the server; if each reads it its own way, encryption means
finding and changing every reader.

## Decision

- A channel is created normal or encrypted and never changes: no
  database login may update `chat.channels.encrypted`. Only private
  channels can be encrypted.
- New encrypted channels need the workspace setting `encryptedChannels`
  (403 otherwise); turning it off keeps existing ones. An organization
  can forbid them during a legal hold (ADR 0023): chat asks the port
  `EncryptionPolicy` and answers 409.
- Encryption is MLS (RFC 9420), ciphersuite 0x0001
  (`MLS_128_DHKEMX25519_AES128GCM_SHA256_Ed25519`), done by ts-mls in a
  browser Web Worker. The server (the `encryption` module) is the MLS
  delivery and authentication service and sees only ciphertext and
  metadata.

### Threat model

The server, its operator and anyone who takes it over may read and
change all the server holds and says, but must not read or forge a
message, or bring a person or device into a group. A member may break
the protocol with their own device. Neither can be kept from
withholding or delaying messages and commits, seeing who talks when, or
stopping a channel.

### Message text

- Metadata and text are stored apart. In an encrypted channel the text
  is the MLS PrivateMessage in base64 (`chat.Sealed`), returned in its
  own field `ciphertext`.
- Previews, notifications, export and workspace-search vectors read
  text only through chat's `BodyReader` port (`Bodies`), which refuses
  encrypted channels; their vectors are never queued or stored. Chat's
  search trigger skips them. Assistants read through chat's
  permission-checked reads and check encryption first: an encrypted
  conversation never goes to a model. Observe mode and version history
  are refused.
- A sealed message's id is a UUIDv7 the browser seals into the
  ciphertext; posting it again answers the stored message. The id's
  time must be within 5 minutes of the server's clock, so nobody places
  a message elsewhere in the history.
- An attachment is stored as `encrypted`, `application/octet-stream`;
  name, type and key travel in the message.
- Not available: server-side search (a local index instead), assistant
  mentions, observe mode, slash commands, translation, assistant
  memory, reactions, link previews, version history. Notifications say
  "New message". Compliance export and legal holds get ciphertext.

### Polls and documents

Members' devices do what the server does elsewhere (ADR 0038).

- **Polls with open ballots** (0.5.0): question and options are sealed
  in the poll's message; in clear the server gets the poll's id, its
  modes and `closesAt`. A ballot names the poll in clear; the server
  takes one per member (a later one replaces it where votes are
  changeable) and none after `closesAt`. Devices tally; the server
  learns who voted and when, never what. A ballot is sealed under the
  epoch's MLS exporter secret and signed by the voter's leaf, not as an
  application message, so no sender ratchet limits when it opens; a
  device keeps an epoch's ballot secret until 7 days after a later
  epoch, none once it left the channel, and opened ballots go to the key
  backup (ADR 0038, "Polls, sealed").
- **Documents** (0.6.0): every Yjs update is a sealed application
  message, stored with the document's id and a position in the current
  epoch; the server applies nothing. After an epoch change the first
  device of a member that holds a document seals its whole state anew,
  one snapshot per document and epoch, from which a new member reads,
  as messages read "from when you joined". Other devices send what a
  snapshot lacks. Live blocks that need the server's reading are not
  available.
- **Anonymous polls** come only after an outside review of their
  design: ballots carry blind signatures (RFC 9474) instead of the
  sender's leaf, so neither the server nor a member links a ballot to a
  person. Until then an encrypted channel has no anonymous poll.

### Groups on the server

The server keeps per channel the epoch, its GroupInfo, the commits in
order, pending welcomes and the seats (devices in the group). It reads
MLS only to its cleartext framing (`groups/framing.go`), without an MLS
library: a commit must be a commit of the channel's group, from the
epoch it names, external exactly when it says so, with the GroupInfo
of the next epoch; a group starts at epoch 0 with the channel's
GroupInfo. The committing browser names the devices it adds and
removes, and the server holds them to the channel:

- Only a commit from the current epoch wins (group row locked); a
  second gets 409 and is made again on top.
- Only members commit, from a device in the group. An external commit
  only adds a device of a person in the group or rejoins its own seat;
  a new person comes in only by a member's add.
- A commit adds only active devices of members not in the group, and
  removes only strays (devices of removed members, revoked devices) and
  the caller's own.
- Only members add members or groups; no group links, no automatic
  joins (default channels, guests' first channel, invitations). An
  admin who is no member brings nobody in. When the account that alone
  owned the channel is deleted, its longest-standing remaining member
  takes it over, never an admin (ADR 0016).
- A sealed message is taken only in the current epoch with no stray in
  the group (`Epochs.Admits`, 409), under a share lock on the group row.
- A commit no browser can apply is reported (`skipCommit`). When at
  least 2 and more than half of the other members with a device in the
  group report it, the server drops it and all later commits, with
  their seats and welcomes. A commit that removes devices, or is
  followed by one, is never skipped (403). Skips are audited; a poster
  with 5 skipped commits in an hour may not commit for an hour (429). A
  member reports one poster at most 5 times an hour, 30 a minute in all.
- When the group cannot go on, a member with a device in it starts the
  next group (`resetEncryptionGroup`), only while a reported commit
  stands (409). Its id is the channel's id, "#" and the generation. Old
  seats and welcomes go; old commits stay 30 days or until the next
  reset (`listCommits` with the generation). Resets are audited, at most
  1 a day per member and 3 a day per channel, not by a member kept from
  committing.
- A member takes a device's KeyPackages at most 10 times an hour (429);
  when none is left, its last-resort KeyPackage is handed out and kept.

Members rely on none of this: the server is trusted with order and
delivery, never with membership.

### Devices and trust

- Each person has an Ed25519 identity key, made in the browser; its
  private half lives only in the key backup.
- Each browser is a device with its own MLS signature key, certified by
  the identity key over `aiyori device certificate v1`, a zero byte,
  the person's id (16 bytes) and the signature key; the server checks
  it. A revocation is the identity key's signature over `aiyori device
  revocation v1`, a zero byte, the person's id and the signature key;
  the group's roster lists revocations under each member's current key.
  A person keeps at most 20 devices, registers at most 200 in all and
  10 a day (429).
- Ids are signed only as lower-case UUIDs. An MLS credential is basic,
  with identity `<userId>:<deviceId>`.
- Each member's browser decides trust and membership
  ([End-to-end encryption](../explanation/encryption.md)): identity
  keys pinned on first use and accepted again only by fingerprint;
  devices trusted by certificate until revoked; a person in the group
  only by a member's explicit add; a removal never undone. The plaintext
  names message id, channel, thread and the sender's count, so the
  server cannot move a message. Keys and group states sit in IndexedDB
  under a non-extractable key. A channel once seen encrypted stays
  encrypted to the browser.

### Recovery and history

- A random 256-bit backup key is wrapped with AES-GCM under HKDF-SHA-256
  of a dedicated passkey's WebAuthn PRF output and of a recovery code
  (160 random bits, 32 Crockford base32 characters in groups of four,
  shown once, confirmed by typing the last group). Nobody else, no
  admin, can recover.
- Renewing the code or removing a passkey makes a new backup key and
  generation. The server takes the new generation's entries only from
  that renewal in a browser session, then switches the wraps (409 for
  another renewal) and the browser drops the old entries. A renewal
  that breaks off leaves the old code working. An old code or removed
  passkey then opens nothing left on the server.
- Each entry carries an HMAC-SHA-256 of its identity, so the server
  stores it once without learning it; at most 20000 per generation.
- Setting up or resetting keys, renewing the code and adding or
  removing a passkey need a browser session (ADR 0009); the rest works
  with scope `encryption:*`. These events, a backup opened and a device
  added or removed are audited.
- Lost passkey and code, or a leaked code, call for a reset
  (`setUpEncryptionKeys`): new identity key, all devices revoked, old
  backup gone.
- A device reads only messages from after it joined ("messages before
  you joined"). A person's new device gets history from their key
  backup, to which each device appends what it decrypted, never from
  other members; it then joins each group by external commit.

### Library

**ts-mls**: the only maintained, permissively licensed (MIT) MLS
package that runs in a browser without own bindings or a Rust
toolchain, about 33 KB gzip, on WebCrypto, tested for interoperability
with OpenMLS and MLS++. Risks: one main maintainer, no formal audit;
versions are pinned and each update's diff is reviewed.

## Consequences

- Every new reader of text goes through `Bodies` or chat's
  permission-checked reads and is switched off for encrypted channels.
- The server can withhold a reset's new key and revocations, so
  browsers keep trusting old devices. A person who reset after losing a
  device checks each channel's log for "removed a device of" them, or
  compares fingerprints in the Encryption tab; where a member sees the
  old key, the members create a new encrypted channel.
- A member who breaks the rules is named in the channel's log; they can
  stop a channel, not read past their removal.
- In a channel of two no report suffices; the member resets instead.
  Most members together could skip a valid commit; the audit names
  them.
- After a reset, devices read the old group from their state, the kept
  commits and the backup; one more than 30 days or a second reset
  behind only from the backup. A server that withholds commits unseen
  leaves nothing to report, so no reset.
- A channel with no member's device in its group cannot be reset; only
  a new channel helps.
- Adding a person takes two steps: membership, then a member's add.
- The current generation's commits are never pruned; the log grows
  with each epoch.

## Alternatives

- **Signal protocol with sender keys**: scales worse with membership
  changes; MLS is the standard for that.
- **OpenMLS or mls-rs in WebAssembly**: no maintained browser package;
  own bindings and a Rust toolchain. Wire's core-crypto is GPL-3.0.
- **Parsing all of MLS on the server**: an unaudited Go library for
  what browsers check anyway.
- **The server deciding membership**: whoever holds the server could
  add a device of anyone they make a member.
- **History from other members**: everyone would hand out old epochs'
  secrets, breaking forward secrecy.
- **Encryption at rest only, or none**: no protection from the operator.
