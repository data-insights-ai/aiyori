// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Sealing and opening a sealed document's entries in the channel's group.
// An entry opens under its epoch's document secret and is signed by the
// writing device's leaf; who wrote it is whom that leaf's credential names.
// What follows from an entry (its place in the chain, the text) is decided
// where the text is read (web/src/features/documents/sealed): here only who
// sealed what.
import { digestOf, fromBase64 } from '../bytes';
import {
  type Membership,
  type Place,
  type Synced,
  isBefore,
  placeOf,
  secretAt,
  senderAt,
  sweepSecrets,
} from '../groups';
import * as mls from '../mls';
import type { Sender } from '../payload';
import type { FirstSnapshot } from '../server';
import type { Store } from '../store';
import { isSealedBy, openUnder, sealUnder } from '../mls';
import { type EntryHead, boundTo, entryOf, headOf, placed } from './entry';
import { DocumentTexts, type KeptSnapshot } from './texts';

/** An entry sealed: what the server is sent, and the hash it is known by. */
export interface SealedEntry {
  sealed: string;
  hash: string;
  /** Where the group was: an entry is taken only in its current epoch. */
  at: Place;
}

/** What a device makes of a stored entry. none: no entry, not signed by the
 * leaf it names, or by a leaf that only names a member's device. unknown: it
 * claims an epoch this device was not in (it joined later, or was away from
 * the group), so nobody vouches for anything it says. closed: signed, and this device has no secret of its
 * epoch any more. broken: signed, and opens to nothing. left: its sender is
 * no longer of the channel. */
export type OpenedEntry = { hash: string } & (
  | { state: 'none' }
  | { state: 'unknown'; head: EntryHead; at: Place }
  | { state: 'closed' | 'broken'; head: EntryHead; at: Place; sender: Sender; left: boolean }
  | {
      state: 'open';
      head: EntryHead;
      at: Place;
      sender: Sender;
      left: boolean;
      plain: string;
    }
);

/** A document a message brings along, with its first snapshot's text. */
export interface NewDocument {
  documentId: string;
  ref: string;
  schema: number;
  plain: string;
}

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

  /** Seals a new document's text in the epoch its message is sealed in. */
  async first(channelId: string, state: Synced['state'], d: NewDocument): Promise<FirstSnapshot> {
    const { documentId, ref, schema, plain } = d;
    const place = { documentId, ref, schema, version: 0, previous: '', others: [] };
    const { sealed } = await this.sealIn(channelId, state, { kind: 'snapshot', ...place }, plain);
    return { documentId, ref, schema, snapshot: sealed };
  }

  /** What this device makes of stored entries, in their order. It throws
   * when the group cannot be read just now: whom a device trusts is asked
   * each time. */
  async open(channelId: string, entries: readonly string[]): Promise<OpenedEntry[]> {
    const synced = await this.p.groups.sync(channelId);
    if (!synced) throw new Error('this device is not in the group');
    await sweepSecrets(this.p.store, channelId, placeOf(synced.state));
    return Promise.all(entries.map((sealed) => this.one(channelId, synced, sealed)));
  }

  private async one(channelId: string, synced: Synced, sealed: string): Promise<OpenedEntry> {
    const hash = await digestOf(encoder.encode(sealed));
    const env = entryOf(sealed);
    if (!env) return { hash, state: 'none' };
    const about = { hash, head: headOf(env), at: { g: env.g, e: env.e } };
    const { store } = this.p;
    const from = await senderAt(store, channelId, synced, env);
    if (from === 'none') return { hash, state: 'none' };
    if (!from) {
      // An epoch this device was in has its leaves, recorded with every
      // commit of the group it applied: this entry names none of them. And
      // the group has not reached a later one, so nobody sealed in it.
      const known = await store.get(`leaves:${mls.groupIdOf(channelId, env.g)}:${String(env.e)}`);
      const ahead = isBefore(placeOf(synced.state), env);
      return known || ahead ? { hash, state: 'none' } : { ...about, state: 'unknown' };
    }
    const bound = boundTo(channelId, env);
    if (!(await isSealedBy(from.signatureKey, bound, env))) return { hash, state: 'none' };
    const { sender } = from;
    const signed = { ...about, sender, left: !synced.people.has(sender.userId) };
    const secret = await secretAt(store, 'document', channelId, env);
    if (!secret) return { ...signed, state: 'closed' };
    const plain = await openUnder(fromBase64(secret), bound, env);
    if (!plain) return { ...signed, state: 'broken' };
    return { ...signed, state: 'open', plain: new TextDecoder().decode(plain) };
  }
}
