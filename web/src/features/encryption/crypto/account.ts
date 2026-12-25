// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A person's keys (docs/adr/0006, "Recovery"): setting them up makes the
// identity key, the backup key and the recovery code; the backup keeps the
// identity key, the identity keys the person's devices pinned and every
// message, sealed poll's ballot and sealed document's snapshot a device
// opened, so a new device opened
// with a passkey or the code gets them all, and nobody else can open it. Renewing the code or
// dropping a passkey makes a new backup key (a new generation), under
// which the entries are stored again, so an old code or passkey opens
// nothing.
import * as backup from './backup';
import { fromBase64 as unb64, toBase64 as b64 } from './bytes';
import { newIdentity } from './trust';
import type { KeptBallot } from './ballots';
import type { KeptSnapshot } from './documents';
import type { Kept } from './client';
import { Conflict, type PasskeyWrap, type Server } from './server';
import type { PeopleRecords } from './groups';
import type { PinRecords } from './trust';

/** A passkey's PRF output for the input its wrap was made with. */
export interface Prf {
  credentialId: Uint8Array;
  salt: Uint8Array;
  output: Uint8Array;
  /** The name of a new passkey, for the person to tell it apart. */
  name?: string;
}

/** The backup key a device holds, and its generation. */
export interface BackupKey {
  key: Uint8Array;
  generation: number;
}

/** What opening the backup gives a device. */
export interface Opened {
  backup: BackupKey;
  identity: { signKey: Uint8Array; publicKey: Uint8Array };
  messages: Kept[];
  ballots: KeptBallot[];
  /** Sealed documents' snapshots. */
  snapshots: KeptSnapshot[];
  /** Every pins entry, for Trust.restore to merge. */
  pins: PinRecords[];
}

type Entry =
  | { k: 'identity'; signKey: string; publicKey: string }
  | ({ k: 'message' } & Kept)
  // A device before ballots were backed up skips this kind of entry.
  | ({ k: 'ballot' } & KeptBallot)
  | ({ k: 'snapshot'; part: number; parts: number } & KeptSnapshot)
  | { k: 'pins'; pins: PinRecords }
  | { k: 'people'; channelId: string; people: PeopleRecords };

/** What an entry is, the same on every device: its dedupe key's input. */
function nameOf(e: Entry): string {
  switch (e.k) {
    case 'identity':
      return 'identity';
    case 'message':
      return `message:${e.channelId}:${e.messageId}`;
    case 'ballot':
      return `ballot:${e.channelId}:${e.digest}`;
    case 'snapshot':
      return `snapshot:${e.channelId}:${e.hash}:${String(e.part)}`;
    case 'people':
      return `people:${e.channelId}:${JSON.stringify(Object.entries(e.people).sort(([u], [v]) => u.localeCompare(v)))}`;
    case 'pins':
      return `pins:${JSON.stringify(Object.entries(e.pins).sort(([u], [v]) => u.localeCompare(v)))}`;
  }
}

/** Stores an entry once: a second device storing it finds it kept. One of
 * a renewal names it. */
async function add(server: Server, b: BackupKey, e: Entry, renewal?: string) {
  await server.addEntry({
    generation: b.generation,
    data: await backup.sealEntry(b.key, e),
    dedupe: await backup.dedupeOf(b.key, nameOf(e)),
    ...(renewal ? { renewal } : {}),
  });
}

const wrapPasskey = async (key: Uint8Array, prf: Prf): Promise<PasskeyWrap> => ({
  credentialId: prf.credentialId,
  wrapped: await backup.wrapWithPrf(key, prf.salt, prf.output),
  ...(prf.name ? { name: prf.name } : {}),
});

/** Sets up (or resets) the person's keys; it returns the recovery code to
 * show once, and what a device needs. A reset revokes every device. */
export async function setUp(server: Server, prf: Prf, reset: boolean) {
  const identity = await newIdentity();
  const key = backup.newBackupKey();
  const code = backup.newRecoveryCode();
  await server.setUpKeys({
    identityKey: identity.publicKey,
    recovery: await backup.wrapWithCode(key, code),
    passkey: await wrapPasskey(key, prf),
    reset,
  });
  const b = { key, generation: 1 };
  await add(server, b, {
    k: 'identity',
    signKey: b64(identity.signKey),
    publicKey: b64(identity.publicKey),
  });
  return { code, backup: b, identity };
}

/** A new backup key under a new recovery code and the passkey the person
 * confirmed with now: the old code and every other passkey open nothing
 * any more. The entries are stored under it first, the identity key
 * before the rest, and only then do the wraps switch to it, so no moment
 * leaves a code that opens a backup without its keys; the old ones go
 * last. The server's renewal makes the new generation this renewal's
 * alone: one started since, or a device that rotated first, makes this one
 * fail (Conflict). */
export async function rotate(server: Server, old: BackupKey, prf: Prf) {
  const opened = await read(server, old);
  const key = backup.newBackupKey();
  const code = backup.newRecoveryCode();
  const { renewal, generation } = await server.startRenewal();
  if (generation !== old.generation + 1) throw new Conflict('another device renewed the backup');
  const b = { key, generation };
  const identityFirst = [...opened.entries].sort(
    (x, y) => Number(y.k === 'identity') - Number(x.k === 'identity'),
  );
  for (const e of identityFirst) await add(server, b, e, renewal);
  await server.rotate({
    renewal,
    generation: b.generation,
    recovery: await backup.wrapWithCode(key, code),
    passkey: await wrapPasskey(key, prf),
  });
  await server.pruneEntries(b.generation);
  return { code, backup: b };
}

/** Stops a passkey from opening the backup, then rotates the backup key
 * with the passkey the person confirmed with (another one). */
export async function removePasskey(server: Server, old: BackupKey, removed: Uint8Array, prf: Prf) {
  if (b64(removed) === b64(prf.credentialId)) throw new Error('confirm with another passkey');
  await server.removePasskey(removed);
  return rotate(server, old, prf);
}

/** The identity key from the backup, to sign with on a device that holds
 * the backup key; undefined when the backup has none of its generation. */
export async function identityOf(server: Server, b: BackupKey) {
  const { entries } = await read(server, b);
  const e = entries.find((x) => x.k === 'identity');
  return e && { signKey: unb64(e.signKey), publicKey: unb64(e.publicKey) };
}

/** Adds a passkey that opens the backup. */
export async function addPasskey(server: Server, b: BackupKey, prf: Prf) {
  await server.addPasskey(await wrapPasskey(b.key, prf));
}

/** A message the device opened or wrote, into the backup. */
export const remember = (server: Server, b: BackupKey, m: Kept) =>
  add(server, b, { k: 'message', ...m });

/** A ballot the device opened or cast, into the backup. */
export const rememberBallot = (server: Server, b: BackupKey, kept: KeptBallot) =>
  add(server, b, { k: 'ballot', ...kept });

/** How much of a snapshot's text one entry holds: sealed and in base64 it
 * stays under what the server takes for one, also when each character is
 * three bytes. */
const partLength = 48 * 1024;

/** A sealed document's snapshot the device opened, into the backup: in
 * parts, as a text may be larger than one entry. */
export async function rememberSnapshot(server: Server, b: BackupKey, s: KeptSnapshot) {
  const parts = Math.max(1, Math.ceil(s.plain.length / partLength));
  for (let part = 0; part < parts; part++) {
    const plain = s.plain.slice(part * partLength, (part + 1) * partLength);
    await add(server, b, { k: 'snapshot', ...s, plain, part, parts });
  }
}

/** The snapshots whose parts are all there. */
function snapshotsOf(entries: readonly Entry[]): KeptSnapshot[] {
  const found = new Map<string, Extract<Entry, { k: 'snapshot' }>[]>();
  for (const e of entries)
    if (e.k === 'snapshot') found.set(e.hash, [...(found.get(e.hash) ?? []), e]);
  return [...found.values()].flatMap((parts) => {
    const [first] = parts;
    if (!first || new Set(parts.map((p) => p.part)).size !== first.parts) return [];
    const { channelId, documentId, version, hash, sender } = first;
    const plain = [...parts].sort((x, y) => x.part - y.part).map((p) => p.plain);
    return [{ channelId, documentId, version, hash, sender, plain: plain.join('') }];
  });
}

/** The device's pins, after a change, into the backup. */
export const rememberPins = (server: Server, b: BackupKey, pins: PinRecords) =>
  add(server, b, { k: 'pins', pins });

/** The people a device keeps of a channel, into the backup. */
export const rememberPeople = (
  server: Server,
  b: BackupKey,
  channelId: string,
  people: PeopleRecords,
) => add(server, b, { k: 'people', channelId, people });

/** Every people entry of a channel in the backup. */
export const backedUpPeople = async (server: Server, b: BackupKey, channelId: string) =>
  (await read(server, b)).entries.flatMap((e) =>
    e.k === 'people' && e.channelId === channelId ? [e.people] : [],
  );

/** Every pins entry of the backup, for a device to merge before it adds
 * its own. */
export const backedUpPins = async (server: Server, b: BackupKey) =>
  (await read(server, b)).entries.flatMap((e) => (e.k === 'pins' ? [e.pins] : []));

/** The PRF input of each passkey's wrap, for the browser to evaluate. */
export async function prfInputs(server: Server) {
  const keys = await server.keys();
  return (keys?.passkeys ?? []).map((p) => ({
    credentialId: p.credentialId,
    salt: backup.prfSaltOf(p.wrapped),
    name: p.name ?? '',
  }));
}

/** Opens the backup with the recovery code or a passkey's PRF output; it
 * throws for a wrong code or passkey. */
export async function recover(
  server: Server,
  by: { code: string } | { prf: Prf },
): Promise<Opened> {
  const keys = await server.keys();
  if (!keys) throw new Error('no keys set up');
  let key: Uint8Array;
  if ('code' in by) {
    key = await backup.unwrapWithCode(keys.recovery, by.code);
  } else {
    const credentialId = b64(by.prf.credentialId);
    const p = keys.passkeys.find((x) => b64(x.credentialId) === credentialId);
    if (!p) throw new Error('not a passkey of this backup');
    key = await backup.unwrapWithPrf(p.wrapped, by.prf.output);
  }
  const b = { key, generation: keys.generation };
  const { entries } = await read(server, b);
  await server.reportRecovered('code' in by ? 'recoveryCode' : 'passkey');
  const opened: Opened = {
    backup: b,
    identity: { signKey: new Uint8Array(), publicKey: new Uint8Array() },
    messages: [],
    ballots: [],
    snapshots: snapshotsOf(entries),
    pins: [],
  };
  for (const e of entries) {
    if (e.k === 'identity')
      opened.identity = { signKey: unb64(e.signKey), publicKey: unb64(e.publicKey) };
    else if (e.k === 'pins') opened.pins.push(e.pins);
    else if (e.k === 'ballot')
      opened.ballots.push({
        channelId: e.channelId,
        digest: e.digest,
        sender: e.sender,
        ballot: e.ballot,
      });
    else if (e.k === 'message')
      opened.messages.push({
        channelId: e.channelId,
        messageId: e.messageId,
        payload: e.payload,
        sender: e.sender,
      });
  }
  if (opened.identity.signKey.length === 0) throw new Error('the backup has no identity key');
  return opened;
}

/** The entries of the backup key's generation, oldest first. One the key
 * does not open is skipped: another device's renewal that lost, or broke
 * off, left it under the same generation with its own key. */
async function read(server: Server, b: BackupKey): Promise<{ entries: Entry[] }> {
  const entries: Entry[] = [];
  let cursor: string | undefined;
  do {
    const page = await server.entries(cursor);
    for (const e of page.items) {
      if (e.generation !== b.generation) continue;
      const opened = await backup.openEntry(b.key, e.data).catch(() => undefined);
      if (opened !== undefined) entries.push(opened as Entry);
    }
    cursor = page.next;
  } while (cursor);
  return { entries };
}
