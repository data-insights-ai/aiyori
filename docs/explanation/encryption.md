# End-to-end encryption

What each member's browser does so that an encrypted channel's trust and
membership hold when the server lies, and what the server keeps and
checks, devices and identity keys, recovery, history and the library.
The decision is [ADR 0006](../adr/0006-end-to-end-encryption.md). The
browser's code is in
`web/src/features/encryption/crypto/` (`trust/`, `groups/`, `store/`);
`attacks.test.ts` plays a lying server against it.

## Trust

- **Pins (trust on first use).** A person's identity key is pinned the
  first time the device sees it; the person's own key comes from their
  key backup's identity entry, never from the server. A changed key
  certifies nothing, and the person's devices are not trusted, until the
  reader accepts it by its fingerprint (SHA-256 as twelve groups of five
  digits, compared with the person out of band). A key that changes again
  after it was shown cannot be accepted unseen. A person shows as
  "unverified" until the reader compared their fingerprint.
- **Pins travel in the key backup.** On every change a browser merges the
  backup's pins entries person by person and seals its own. Only a higher
  count of accepted key changes replaces a key, a comparison is never
  lost, revoked device keys merge as a union, and the order the server
  serves entries in counts for nothing. Two devices that hold different
  keys for a person at one count show the key warning.
- **Devices.** A device is trusted when this browser verified its
  certificate against the owner's pinned key. Trust ends only when the
  owner's identity key revokes it, the owner leaves the channel, or the
  pin is replaced; a roster that leaves it out or a server that calls it
  revoked ends nothing. A verified revocation is kept with the pin, so a
  server that serves the device again gets it trusted nowhere, until the
  reader accepts a new identity key of the person. A revoked device
  still counts for the epochs before its revocation, never for adding a
  device or joining now. One whose owner only left the channel counts
  through the epoch the group was in then, for as long as its leaf sat in
  the group (`trust/leaving.ts`): until a member's next commit takes it
  out, what the person wrote last cannot be told from what they seal after
  they left. That holds after the channel started its next group too, for
  the epochs of the old one this browser recorded. Revoked or under a
  changed key later, it loses that epoch, and all of an old group's; the
  server tells a channel only its members' revocations, so one made after the
  person left is heard where they share another channel or come back. An
  epoch the server claims counts only until it claims a lower one. The cost: a dishonest server can still list something the
  person sealed in that epoch, a message or a document's change, as theirs;
  an honest one takes nothing of who is no member. A ballot of theirs counts
  no more either way, as its device must be trusted now.
- **Commits and trust are separate.** Whether a commit counts, every
  member decides alike: the authentication service needs a leaf to name
  a device and nothing else. Whom it trusts, each browser decides: before
  it writes, it commits out every leaf it does not trust now, and a
  message from an untrusted device shows as unverified.
- **A leaf is a device only with its key.** MLS lets any leaf name any
  device, so wherever a browser reads who a leaf is (a message, a ballot,
  a commit), it compares the leaf's signature key with the one the device
  was certified with (`trust/leaf.ts`). A leaf with another key, or naming
  a device that a member's pinned identity key neither certifies nor
  revokes, is nobody's: what it sealed opens as no message, no ballot
  and no document's entry, a person it adds is not in the group, and its
  joins, its removals and a member's add of it are flagged. A device whose
  certificate the browser gets only later counts from then on. Where the
  browser cannot tell (the person left, or their changed key is not
  accepted), the message shows as unverified.
- **Fail closed** when joining, adding a device and opening a message: a
  leaf is accepted only when this browser verified that device; a
  KeyPackage only when its credential is the device asked for, with its
  certified key; a welcome or GroupInfo only for the group whose id is
  the channel's, in its current generation.
- **Welcomes.** A browser that knew none of the channel's people takes
  the tree's. One that knew them (let in again) keeps its own, unless the
  welcome's maker, the leaf whose key signed the GroupInfo, is a device
  it trusts now of a person in them; otherwise the tree's newcomers are
  strangers, committed out before it writes. ts-mls keeps no signer, so
  the browser notes the key it verified the GroupInfo with.

The limit of trust on first use, also said in the handbook: a device
that first meets a person trusts whatever key the server shows then, and
only comparing fingerprints finds that lie. The pins in the backup narrow
this to the person's first device; a key reset makes a new identity key
that every member must compare again.

## Membership

Who is in a group is what its own commits say, checked by each browser,
never what the server lists.

- A person comes in only by a member's add, which the member's browser
  commits on the member's explicit action. Being made a member of the
  channel brings nobody into the group.
- Each browser keeps the group's people: those in it when it joined and
  those added since by a commit. Before it writes, it adds the new
  devices of these people only and commits out every leaf it does not
  trust now or of a person not among them; if the server refuses that,
  it writes nothing.
- Every browser applies each commit by the same rules: MLS's own checks,
  a leaf naming a device, and the committer's GroupInfo stating exactly
  the group (id, epoch, tree, transcript) the commit leads to. So a
  commit one member cannot apply, none can.
- A browser that cannot apply a commit reports it and joins again by an
  external commit that replaces its own leaf, from the server's GroupInfo
  of the server's epoch. This also covers a path secret the committer
  garbled for some members only. It keeps the people it knew; someone
  added by the commit it could not apply is listed as waiting until it
  adds them itself.
- When that GroupInfo cannot be joined either, the browser keeps its
  state until the commit is skipped (ADR 0006). A browser whose state
  is off the server's chain joins again the same way, so all end on one
  chain; messages sent on an abandoned branch stay unreadable to the
  others.
- **A removal is never undone**, and the browser enforces it. It keeps
  per group the devices that left the tree, and while it is in the group
  it joins no GroupInfo or welcome whose tree holds one, whatever the
  epoch, since a server can fork the group from before the removal and
  number the fork past it. It stays stuck instead. Only a commit it
  applies takes such a device back in, and only a commit that removes the
  browser itself makes it forget them; nothing the server says does. Not
  covered: a device whose person left, unrevoked, while this browser was
  out of the group; its welcome looks like a member's.
- A browser that still cannot follow the group offers to start the
  channel's next group. It makes it with its own device, keeps the old
  group's last state to read the old messages, and adds the devices of
  the group's people.
- Each processed commit is checked and kept as the channel's log, which
  the UI shows ("Ada added Bob"). A device that joined by itself must be
  a device of a person in the group at that time, else its join is
  flagged. So is the join of a device that was revoked or whose owner's
  identity key changed, if this browser had seen that in this channel
  before that commit. One whose trust ended only later (it was
  revoked, its owner left or their identity key changed, while the reader
  was away or before the browser knew) is not flagged: its join broke no
  rule. The same holds for who added a person: the add is not flagged, but
  a member trusted now has to add the person again. Every device not trusted
  now is committed out, flagged or not. A removed device must be one not
  trusted now, one of a person this browser knew had left, or the
  committer's own, else the removal is flagged. A flagged commit is still processed, so the
  group goes on.
- A commit's secrets are erased only once the server answered, so a
  commit the server stored without confirming is settled from the
  server's list.

## In the browser

- The crypto worker keeps the device's keys and the groups' states in
  IndexedDB (`aiyori-e2ee-<person>`), sealed with AES-GCM under a
  non-extractable key in the same database. Script can use that key but
  not export it. This guards against reading the stored values out; it
  does not guard against whoever copies the browser profile, nor against
  script running in the app's origin.
- A device that holds keys asks for persistent storage. When the store
  vanishes (evicted, site data cleared), the worker restarts on an empty
  store and the app offers to restore the device from the key backup.
- Signing out keeps both databases (`aiyori-e2ee-<person>` and
  `aiyori-sealed-<person>`), so the device reads on at the next sign-in.
  "Sign out and forget this device", and every sign-out of a guest,
  first revokes the device: a revocation signed with the identity key,
  which it takes from the key backup, and the device's removal on the
  server. Then it deletes both databases, marks the device forgotten in
  localStorage, so no tab of the browser opens them again until the
  server next says the person is signed in (a sign-in, also a sign-on
  that returns on a new page, or a sign-out that failed), and deletes them
  once more after the sign-out. It revokes
  only while the backup holds all the device opened; when the backup is
  full or stale, holds no current key, or the server refuses the
  revocation, messages may be kept only on this device. The app then asks a member first: on
  yes it deletes the databases and the device stays listed until it is
  revoked from another device; "Only sign out" signs out and keeps them;
  Cancel, Escape or closing the question leaves the person signed in. A
  guest is not asked: a guest's databases are always deleted.
- A message's plaintext names its id, channel, thread and the sending
  device's count of its messages there. A message the server lists
  elsewhere or out of order shows as unverified, kept apart.
- The composer of an encrypted channel writes only through the worker;
  until the device is in the group it says "this device can't write
  yet".
- **Encrypted is one-way.** A channel counts as encrypted when the server
  says so or when the person's marks on this browser hold it. A channel
  is marked the first time the server calls it encrypted and whenever a
  device stores or drops a group of it, so a key reset keeps the marks.
  The marks live in their own database (`aiyori-sealed-<person>`,
  `sealedChannels.ts`), which the page reads without the worker, and
  reach the person's other tabs at once. Every write of text or file
  names the server reads into a channel passes one check (`plainOnly`,
  `web/src/features/chat/encryptedHere.ts`) and goes only into a channel
  known not to be encrypted. A browser that never met the channel as
  encrypted trusts the server's word, as on first use.

## The design

Some conversations (HR, legal, incidents) should be hidden from the
server's operator. Search, previews, export and assistants read message
text on the server; if each reads it its own way, encryption means
finding and changing every reader.

### Channels

- A channel is created normal or encrypted and never changes: no
  database login may update `chat.channels.encrypted`. Only private
  channels can be encrypted.
- New encrypted channels need the workspace setting `encryptedChannels`
  (403 otherwise); turning it off keeps existing ones. An organization
  can forbid them during a legal hold ([Legal holds and eDiscovery](../explanation/legal-holds.md)): chat asks the port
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

Members' devices do what the server does elsewhere ([Record, documents and polls](../explanation/documents-and-polls.md)).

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
  backup ([Record, documents and polls](../explanation/documents-and-polls.md), "Polls, sealed").
- **Documents** (0.6.0): a commit is sealed as a ballot is, under a secret
  of its own from the epoch's exporter and signed by the sender's leaf, and
  bound to its document and version and to what came before it, so a server
  that shows members different commits is found out. The server orders
  commits, applies none and refuses one made on an older version, which the
  device moves itself and seals anew. Devices hold each to the schema and
  the limits. After an epoch change, and before retention would take the
  last one, one device seals the whole state, from which a new member
  reads; a member's device that holds another text adds an objection, and
  the document is read only until a member settles it. Live blocks that need the server's reading are not
  available ([Record, documents and polls](../explanation/documents-and-polls.md), "Documents, sealed").
- **Anonymous polls**: a ballot carries a blind signature (RFC 9474)
  instead of the sender's leaf and comes in a request without session, so
  neither the server nor a member links it to a person
  ([Anonymous ballots](../reference/anonymous-ballots.md), with what this
  does not hide). No outside cryptographer has reviewed
  them yet.

### Groups on the server

The server keeps per channel the epoch, its GroupInfo, the commits in
order, pending welcomes and the seats (devices in the group). It reads
MLS only to its cleartext framing (`groups/framing.go`), without an MLS
library: a commit must be a commit of the channel's group, from the
epoch it names, external exactly when it says so and then joining as
the committing device with its registered key, with the GroupInfo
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
  (Trust and Membership above): identity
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
  backup gone. A client that means to set up first keys sends
  `reset: false`; for a person who has keys the server then changes
  nothing (409), so a page that could not read them resets nothing.
- A device keeps what it seals before it posts it, since MLS gives no
  sender its own message back. A post whose answer was lost shows from
  there, and sent again it goes under its first id, which the server
  takes once.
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

### Consequences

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
  with each epoch. A browser far behind reads it in pages of at most
  100 commits and 4 MiB.

### Alternatives weighed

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
