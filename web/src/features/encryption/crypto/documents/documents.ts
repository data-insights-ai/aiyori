// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Sealing and opening a sealed document's entries in the channel's group.
// An entry opens under its epoch's document secret and is signed by the
// writing device's leaf; who wrote it is whom that leaf's credential names.
// What follows from an entry (its place in the chain, the text) is decided
// where the text is read (web/src/features/documents/sealed): here only who
// sealed what.
import { digestOf, fromBase64 } from '../bytes';
import { type Membership, type Synced, type Place, placeOf, secretAt, senderAt } from '../groups';
import * as mls from '../mls';
import type { Sender } from '../payload';
import type { Store } from '../store';
import { isSealedBy, openUnder, sealUnder } from '../underSecret';
import { type EntryHead, boundTo, entryOf, headOf, placed } from './entry';
import { DocumentTexts, type KeptSnapshot } from './texts';

/** An entry sealed: what the server is sent, and the hash it is known by. */
export interface SealedEntry {
  sealed: string;
  hash: string;
  /** Where the group was: an entry is taken only in its current epoch. */
  at: Place;
}

/** What a device makes of a stored entry. none: no entry, or not signed by
 * the leaf it names. unknown: of an epoch this device kept nothing of (it
 * joined later). closed: signed, and this device has no secret of its
 * epoch any more. broken: signed, and opens to nothing. */
export type OpenedEntry = { hash: string } & (
  | { state: 'none' }
  | { state: 'unknown'; head: EntryHead; at: Place }
  | { state: 'closed' | 'broken'; head: EntryHead; at: Place; sender: Sender }
  | { state: 'open'; head: EntryHead; at: Place; sender: Sender; plain: string }
);

const encoder = new TextEncoder();

export class Documents {
  readonly texts: DocumentTexts;

  constructor(
    private readonly p: {
      store: Store;
      groups: Membership;
      device: mls.DeviceKeys;
      synced: (channelId: string) => Promise<Synced>;
      backup: (s: KeptSnapshot) => Promise<void>;
    },
  ) {
    this.texts = new DocumentTexts(p.store, p.backup);
  }

  /** Where the channel's group is now, for this device a member of it. */
  async place(channelId: string): Promise<Place> {
    return placeOf((await this.p.synced(channelId)).state);
  }

  /** Seals an entry in the group's current epoch. */
  async seal(channelId: string, head: EntryHead, plain: string): Promise<SealedEntry> {
    const { state } = await this.p.synced(channelId);
    return this.sealIn(channelId, state, head, plain);
  }

  /** Seals an entry in a state's epoch: with a message sealed there too. */
  async sealIn(
    channelId: string,
    state: Synced['state'],
    head: EntryHead,
    plain: string,
  ): Promise<SealedEntry> {
    const { deviceId, signKey } = this.p.device;
    const leaf = mls.leaves(state).find((l) => l.deviceId === deviceId)?.leaf;
    if (leaf === undefined) throw new Error('this device is not in the group');
    const at = placeOf(state);
    const place = placed(head, { ...at, l: leaf });
    const secret = await mls.epochSecret(state, 'document');
    const seal = await sealUnder(secret, signKey, boundTo(channelId, place), encoder.encode(plain));
    const sealed = JSON.stringify({ ...place, ...seal });
    return { sealed, hash: await digestOf(encoder.encode(sealed)), at };
  }

  /** What this device makes of stored entries, in their order. It throws
   * when the group cannot be read just now: whom a device trusts is asked
   * each time. */
  async open(channelId: string, entries: readonly string[]): Promise<OpenedEntry[]> {
    const synced = await this.p.groups.sync(channelId);
    if (!synced) throw new Error('this device is not in the group');
    return Promise.all(entries.map((sealed) => this.one(channelId, synced, sealed)));
  }

  private async one(channelId: string, synced: Synced, sealed: string): Promise<OpenedEntry> {
    const hash = await digestOf(encoder.encode(sealed));
    const env = entryOf(sealed);
    if (!env) return { hash, state: 'none' };
    const about = { hash, head: headOf(env), at: { g: env.g, e: env.e } };
    const { store } = this.p;
    const from = await senderAt(store, channelId, synced, env);
    if (!from) {
      // An epoch this device was in has its leaves: this one names none.
      const known = await store.get(`leaves:${mls.groupIdOf(channelId, env.g)}:${String(env.e)}`);
      return known ? { hash, state: 'none' } : { ...about, state: 'unknown' };
    }
    const bound = boundTo(channelId, env);
    if (!(await isSealedBy(from.signatureKey, bound, env))) return { hash, state: 'none' };
    const { sender } = from;
    const secret = await secretAt(store, 'document', channelId, env);
    if (!secret) return { ...about, state: 'closed', sender };
    const plain = await openUnder(fromBase64(secret), bound, env);
    if (!plain) return { ...about, state: 'broken', sender };
    return { ...about, state: 'open', sender, plain: new TextDecoder().decode(plain) };
  }
}
