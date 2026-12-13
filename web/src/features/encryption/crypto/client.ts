// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// One device of a person in its encrypted channels (docs/adr/0006): it
// registers with a certificate from the identity key, keeps its groups in
// step (membership.ts), and encrypts and opens messages. Each message
// carries where it belongs (its id, channel and thread) and its sender as
// the group says it, never as the server lists it: one the server lists
// elsewhere is shown unverified and kept apart. What it opened or wrote it
// keeps, and hands to the key backup, because MLS gives no sender its own
// message back and no later device the past.
import type { ClientState } from 'ts-mls';

import { fromBase64, toBase64, uuidV7 } from './bytes';
import { Stuck, Membership, type Synced } from './groups';
import { certify, holdsStrangers } from './trust';
import * as mls from './mls';
import {
  type Content,
  type Kept,
  type Listed,
  type Opened,
  type Payload,
  type Sender,
  decodePayload,
  encodePayload,
} from './payload';
import { Conflict, type Server, type Skipped } from './server';
import { type Store, getJson, putJson } from './store';
import type { Change, PeopleBackup } from './groups';
import type { PinBackup, ChannelTrust } from './trust';

/** What the device hands to the key backup. */
export interface Backup {
  message: (entry: Kept) => Promise<void>;
  pins: PinBackup;
  people: PeopleBackup;
}

export type { Kept, Opened };

/** Where the device stands in a channel, for the page. */
export interface ChannelState {
  /** The device is in the group and may write. */
  ready: boolean;
  /** The device cannot follow the group (a commit nobody can apply that
   * the server holds on to, or a group it withholds). */
  stuck: boolean;
  /** A reported commit stands: a member may start the next group. */
  resettable: boolean;
  /** The people in the group, as this device keeps them. */
  people: string[];
  /** Members not in the group yet, whom the reader may add. */
  waiting: string[];
  /** Who changed the group, from its commits, newest last. */
  log: Change[];
  /** Commits of the current group that no member could apply, newest
   * first, as the server lists them. */
  skipped: Skipped[];
  /** Who started the current group by a reset, and when. */
  started?: { by: string; at: string };
}

interface Saved {
  userId: string;
  deviceId: string;
  signKey: string;
  publicKey: string;
}

type Stored = { payload: Payload; sender: Sender };

/** The device could not join a channel's group (not added yet, no group). */
export class NotReady extends Error {
  constructor(channelId: string) {
    super(`this device cannot write in ${channelId} yet`);
    this.name = 'NotReady';
  }
}

function ignoreConflict(e: unknown) {
  if (!(e instanceof Conflict)) throw e;
}

/** Where a message is kept; one the server lists elsewhere is kept apart,
 * so it never takes the place of the message listed under that id. */
const kept = (channelId: string, id: string, misplaced = false) =>
  `${misplaced ? 'misplaced' : 'msg'}:${channelId}:${id}`;

/** A message this device could not open: one sent before it joined, or
 * one it cannot read yet. */
function unopened(m: Listed, joined: number): Opened {
  const sent = mls.epochOf(m.ciphertext);
  return sent !== undefined && Number(sent) < joined
    ? { state: 'beforeJoined' }
    : { state: 'notYet' };
}

/** An opened message, unverified when misplaced or listed before an
 * earlier one of its sender; last holds each sender's highest count. */
function inOrder(o: Stored & { misplaced?: true | undefined }, last: Map<string, number>): Opened {
  const { payload, sender, misplaced } = o;
  const seen = last.get(sender.deviceId) ?? 0;
  last.set(sender.deviceId, Math.max(seen, payload.seq));
  const verified = sender.verified && seen < payload.seq && !misplaced;
  return {
    state: 'open',
    payload,
    sender: { ...sender, verified },
    ...(misplaced ? { misplaced } : {}),
  };
}

export class Client {
  private readonly groups: Membership;

  private constructor(
    private readonly server: Server,
    private readonly store: Store,
    readonly device: mls.DeviceKeys,
    private readonly backup: Backup,
  ) {
    this.groups = new Membership(server, store, device, backup);
  }

  /** The device this store holds; undefined before it was enrolled. */
  static async open(server: Server, store: Store, backup: Backup): Promise<Client | undefined> {
    const s = await getJson<Saved>(store, 'device');
    if (!s) return undefined;
    const keys = { ...s, signKey: fromBase64(s.signKey), publicKey: fromBase64(s.publicKey) };
    return new Client(server, store, keys, backup);
  }

  /** Makes a device: its signature key, certified by the identity key,
   * registered, with KeyPackages on the server. */
  static async enroll(p: {
    server: Server;
    store: Store;
    userId: string;
    identitySignKey: Uint8Array;
    name: string;
    backup: Backup;
  }): Promise<Client> {
    const pair = await (await mls.ciphersuite()).signature.keygen();
    const certificate = await certify(p.identitySignKey, p.userId, pair.publicKey);
    const d = await p.server.registerDevice({
      name: p.name,
      signatureKey: pair.publicKey,
      certificate,
    });
    const keys = {
      userId: p.userId,
      deviceId: d.id,
      signKey: pair.signKey,
      publicKey: pair.publicKey,
    };
    await putJson(p.store, 'device', {
      userId: keys.userId,
      deviceId: keys.deviceId,
      signKey: toBase64(keys.signKey),
      publicKey: toBase64(keys.publicKey),
    } satisfies Saved);
    const c = new Client(p.server, p.store, keys, p.backup);
    await c.groups.packages.refill(0);
    return c;
  }

  /** What this device trusts of people's identity keys. */
  get trust() {
    return this.groups.trust;
  }

  /** Where the device stands in a channel; undefined before its group. */
  async channel(channelId: string): Promise<ChannelState | undefined> {
    // Only a group this device cannot follow is stuck; a network error or
    // a failing server is no reason to offer the channel's next group.
    let stuck = false;
    const synced = await this.groups.sync(channelId).catch((e: unknown) => {
      if (!(e instanceof Stuck)) throw e;
      stuck = true;
      return undefined;
    });
    const roster = synced?.roster ?? (await this.server.group(channelId));
    // No group yet: this device's first message makes it (synced).
    const none = { people: [], waiting: [], log: [], skipped: [] };
    if (!roster) return { ready: true, stuck, resettable: false, ...none };
    const people = synced?.people ?? (await this.groups.changes.people(channelId));
    return {
      ready: synced !== undefined,
      stuck,
      resettable: roster.reported,
      people: [...people],
      waiting: roster.members.map((m) => m.userId).filter((u) => !people.has(u)),
      log: await this.groups.changes.log(channelId),
      skipped: roster.skipped,
      ...(roster.started ? { started: roster.started } : {}),
    };
  }

  /** Starts the channel's next group, when the members' group cannot go
   * on, and adds the devices of the people in it. */
  async restart(channelId: string) {
    await this.groups.restart(channelId);
    await this.synced(channelId);
  }

  /** Adds a member to the channel's group, on the reader's explicit
   * action; NotReady when this device is not in it. */
  async invite(channelId: string, userId: string) {
    for (let attempt = 0; attempt < 4; attempt++) {
      const synced = await this.groups.sync(channelId);
      if (!synced) throw new NotReady(channelId);
      if (await this.groups.invite(channelId, synced, userId)) return;
    }
    throw new NotReady(channelId);
  }

  private async synced(channelId: string): Promise<Synced> {
    for (let attempt = 0; attempt < 4; attempt++) {
      const synced = await this.groups.sync(channelId);
      if (synced) {
        const state = await this.groups.admit(channelId, synced);
        if (state) return { ...synced, state };
        continue;
      }
      // The first message of a channel makes its group; of two members
      // who try at once, one wins and the other waits for the winner's add.
      if (!(await this.groups.missing(channelId))) break;
      await this.groups.create(channelId).catch(ignoreConflict);
    }
    throw new NotReady(channelId);
  }

  /** Encrypts and posts a message under an id this device chose, sealed
   * with its channel and thread; it returns the id. */
  async send(
    channelId: string,
    content: Content,
    extra: { threadRootId?: string; attachmentIds?: string[] } = {},
  ) {
    const id = uuidV7();
    const seq = ((await getJson<number>(this.store, `seq:${channelId}`)) ?? 0) + 1;
    await putJson(this.store, `seq:${channelId}`, seq);
    const payload: Payload = {
      v: 2,
      id,
      channelId,
      threadRootId: extra.threadRootId ?? null,
      seq,
      ...content,
    };
    for (let attempt = 0; attempt < 4; attempt++) {
      const synced = await this.synced(channelId);
      const sealed = await mls.encrypt(synced.trust.now, synced.state, encodePayload(payload));
      // The ratchet moved on whether or not the server takes the message:
      // a key is never used twice.
      await this.groups.states.save(channelId, sealed.state);
      try {
        const posted = await this.server.postSealed(channelId, {
          id,
          ciphertext: sealed.ciphertext,
          epoch: Number(mls.epoch(synced.state)),
          ...extra,
        });
        if (posted.id !== id) throw new Error('the server posted the message under another id');
        await this.keep({ channelId, messageId: id, payload, sender: this.me() }, false);
        return id;
      } catch (e) {
        if (!(e instanceof Conflict)) throw e;
      }
    }
    throw new NotReady(channelId);
  }

  private me(): Sender {
    return { userId: this.device.userId, deviceId: this.device.deviceId, verified: true };
  }

  private async keep(k: Kept, misplaced: boolean) {
    await putJson(this.store, kept(k.channelId, k.messageId, misplaced), {
      payload: k.payload,
      sender: k.sender,
    } satisfies Stored);
    if (!misplaced) await this.backup.message(k);
  }

  /** Takes messages from the key backup into what the device keeps; a
   * message it keeps already stays as it is. */
  async restore(entries: Kept[]) {
    for (const e of entries) {
      const key = kept(e.channelId, e.messageId);
      if (e.payload.id !== e.messageId || e.payload.channelId !== e.channelId) continue;
      if (!(await this.store.get(key)))
        await putJson(this.store, key, { payload: e.payload, sender: e.sender } satisfies Stored);
    }
  }

  /** Opens messages of a channel, oldest first. */
  async read(channelId: string, messages: Listed[]): Promise<Map<string, Opened>> {
    const out = new Map<string, Opened>();
    const synced = await this.groups.sync(channelId).catch(() => undefined);
    const joined =
      (await getJson<number>(this.store, `joined:${channelId}`)) ?? Number.POSITIVE_INFINITY;
    let state = synced?.state;
    // The sending devices' messages in listing order: one that comes
    // before its sender's earlier one is out of order.
    const last = new Map<string, number>();
    for (const m of messages) {
      const opened =
        (await this.kept(channelId, m.id)) ??
        (synced ? await this.openFresh(channelId, synced.trust, state, m) : undefined);
      if (opened?.state) state = opened.state;
      out.set(m.id, opened ? inOrder(opened, last) : unopened(m, joined));
    }
    // A device trusted no longer is committed out at once, not only before
    // this device writes; a server that refuses leaves it to the next send.
    if (synced && holdsStrangers(synced))
      await this.groups
        .admit(channelId, { ...synced, state: state ?? synced.state })
        .catch(() => undefined);
    return out;
  }

  private async kept(channelId: string, id: string) {
    for (const misplaced of [false, true]) {
      const k = await getJson<Stored>(this.store, kept(channelId, id, misplaced));
      if (k) return { ...k, misplaced: misplaced || undefined, state: undefined };
    }
    return undefined;
  }

  /** Opens a message with the state of the group it was sent in: the
   * current one, or that of an earlier generation (archivedAt). */
  private async openFresh(
    channelId: string,
    trust: ChannelTrust,
    state: ClientState | undefined,
    m: Listed,
  ) {
    const group = mls.messageGroup(m.ciphertext);
    if (group?.channelId !== channelId) return undefined;
    const current = state !== undefined && mls.groupGeneration(state) === group.generation;
    const { states, chain } = this.groups;
    const from = current ? state : await states.archivedAt(m.ciphertext, chain);
    if (!from) return undefined;
    const earlier = !current;
    const fresh = await this.open(channelId, trust, { state: from, earlier }, m.ciphertext);
    if (!fresh) return undefined;
    if (current) await states.save(channelId, fresh.state);
    else await states.archive(channelId, fresh.state);
    const { payload } = fresh;
    const misplaced =
      payload.id !== m.id ||
      payload.channelId !== channelId ||
      payload.threadRootId !== (m.threadRootId ?? null);
    await this.keep({ channelId, messageId: m.id, payload, sender: fresh.sender }, misplaced);
    return {
      ...fresh,
      state: current ? fresh.state : undefined,
      misplaced: misplaced || undefined,
    };
  }

  private async open(
    channelId: string,
    trust: ChannelTrust,
    { state, earlier }: { state: ClientState; earlier: boolean },
    ciphertext: Uint8Array,
  ) {
    const epoch = Number(mls.epochOf(ciphertext));
    // Epochs count anew in each generation of the channel's group; an
    // earlier one's senders count only while trusted now.
    const group = mls.groupIdOf(channelId, mls.groupGeneration(state));
    try {
      const r = await mls.decrypt(earlier ? trust.now : await trust.at(epoch), state, ciphertext);
      // The sender is the leaf that encrypted, in the epoch it encrypted in.
      const owners = await getJson<{ leaf: number; userId: string; deviceId: string }[]>(
        this.store,
        `leaves:${group}:${String(epoch)}`,
      );
      const leaf = owners?.find((o) => o.leaf === r.sender);
      const payload = decodePayload(r.plain);
      if (!payload || !leaf) return undefined;
      const people = await getJson<string[]>(this.store, `peopleAt:${group}:${String(epoch)}`);
      // Trusted then, and in the group by a member's add then.
      const valid = earlier
        ? trust.current.get(leaf.deviceId)?.userId === leaf.userId
        : trust.validAt(leaf.deviceId, leaf.userId, epoch);
      const verified = valid && (people?.includes(leaf.userId) ?? false);
      return {
        state: r.state,
        payload,
        sender: { userId: leaf.userId, deviceId: leaf.deviceId, verified },
      };
    } catch {
      return undefined;
    }
  }
}
