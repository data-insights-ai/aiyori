# End-to-end encryption

What each member's browser does so that an encrypted channel's trust and
membership hold when the server lies. [ADR 0006](../adr/0006-end-to-end-encryption.md)
decides the design: what the server keeps and checks, devices and
identity keys, recovery, history and the library. The code is in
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
  device or joining now.
- **Commits and trust are separate.** Whether a commit counts, every
  member decides alike: the authentication service needs a leaf to name
  a device and nothing else. Whom it trusts, each browser decides: before
  it writes, it commits out every leaf it does not trust now, and a
  message from an untrusted device shows as unverified.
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
  of a person in the group, else it is a stranger, flagged and committed
  out. A removed device must be one not trusted now or the committer's
  own, else the removal is flagged. A flagged commit is still processed,
  so the group goes on.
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
