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

import { AnonymousBallots } from './anonymous';
import { Ballots, type KeptBallot } from './ballots';
import { fromBase64, toBase64, uuidV7 } from './bytes';
import { Documents, type KeptSnapshot, type NewDocument } from './documents';
import { Membership, type Place, Stuck, type Synced, placeOf, placeOfMessage } from './groups';
import { certify, holdsStrangers } from './trust';
import * as mls from './mls';
import { Opening, type Stored, UnsentMessages, inOrder, unopened } from './messages';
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
import { Conflict, type SealedPollModes, type Server, type Skipped } from './server';
import { type Store, getJson, putJson } from './store';
import type { Change, PeopleBackup } from './groups';
import type { PinBackup, ChannelTrust } from './trust';

/** What the device hands to the key backup. */
export interface Backup {
  message: (entry: Kept) => Promise<void>;
  ballot: (entry: KeptBallot) => Promise<void>;
  document: (entry: KeptSnapshot) => Promise<void>;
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

/** What a sent message names in clear beside its ciphertext: its thread,
 * its files, a poll's modes and a document's first snapshot, sealed as it is
 * posted. */
export interface Extra {
  threadRootId?: string;
  attachmentIds?: string[];
  sealedPoll?: SealedPollModes;
  document?: NewDocument;
}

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

export class Client {
  private readonly groups: Membership;
  private readonly opening: Opening;
  private readonly unsent: UnsentMessages<Extra>;
  /** A sealed poll's ballots, cast and opened in the channel's group. */
  readonly ballots: Ballots;
  /** An anonymous sealed poll's, sent and counted. */
  readonly anonymous: AnonymousBallots;
  /** Sealed documents' entries, and what this device keeps of the texts. */
  readonly documents: Documents;

  private constructor(
    private readonly server: Server,
    private readonly store: Store,
    readonly device: mls.DeviceKeys,
    private readonly backup: Backup,
  ) {
    this.groups = new Membership(server, store, device, backup);
    this.opening = new Opening(store, this.groups);
    this.unsent = new UnsentMessages(store);
    this.ballots = new Ballots({
      server,
      store,
      groups: this.groups,
      device,
      synced: (channelId) => this.synced(channelId),
      backup: (b) => backup.ballot(b),
    });
    this.anonymous = new AnonymousBallots({
      server,
      store,
      groups: this.groups,
      device,
      synced: (channelId) => this.synced(channelId),
      message: (channelId, id) => getJson<Stored>(store, kept(channelId, id)),
    });
    this.documents = new Documents({
      store,
      groups: this.groups,
      device,
      synced: (channelId) => this.synced(channelId),
      backup: (s) => backup.document(s),
    });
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
   * with its channel and thread; it returns the id. One whose post went
   * unanswered goes again under the id it had, as it may be posted. */
  async send(channelId: string, content: Content, extra: Extra = {}) {
    const seq = ((await getJson<number>(this.store, `seq:${channelId}`)) ?? 0) + 1;
    const payload: Payload = {
      v: 2,
      kind: 'message',
      id: uuidV7(),
      channelId,
      threadRootId: extra.threadRootId ?? null,
      seq,
      ...content,
    };
    const before = await this.unsent.again(payload, extra, (p) => this.post(p, extra));
    if (before) return before;
    await putJson(this.store, `seq:${channelId}`, seq);
    return this.post(payload, extra);
  }

  private async post(payload: Payload, extra: Extra) {
    const { id, channelId } = payload;
    const { document, ...clear } = extra;
    await this.unsent.keep(payload, extra);
    for (let attempt = 0; attempt < 4; attempt++) {
      const synced = await this.synced(channelId);
      const sealed = await mls.encrypt(synced.trust.now, synced.state, encodePayload(payload));
      // The ratchet moved on whether or not the server takes the message:
      // a key is never used twice.
      await this.groups.states.save(channelId, sealed.state);
      const first = document && (await this.documents.first(channelId, synced.state, document));
      const at = placeOf(synced.state);
      const modes = clear.sealedPoll;
      try {
        const posted = await this.server.postSealed(channelId, {
          id,
          ciphertext: sealed.ciphertext,
          epoch: Number(mls.epoch(synced.state)),
          ...clear,
          ...(modes ? { sealedPoll: await this.anonymous.modesOf(payload, at, modes) } : {}),
          ...(first ? { document: first } : {}),
        });
        if (posted.id !== id) throw new Error('the server posted the message under another id');
        // One posted before, whose answer was lost, was sealed where it says.
        await this.sent(payload, posted.ciphertext ? placeOfMessage(posted.ciphertext) : at);
        return id;
      } catch (e) {
        if (!(e instanceof Conflict)) throw e;
      }
    }
    throw new NotReady(channelId);
  }

  /** Keeps a message of this device the server is known to have, sealed
   * at a place. */
  private async sent(payload: Payload, at: Place | undefined) {
    const { channelId, id } = payload;
    await this.anonymous.keepKeys(payload, at);
    await this.keep({ channelId, messageId: id, payload, sender: this.me() }, false);
    await this.unsent.drop(channelId, id);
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
    const unsent = await this.unsent.of(channelId);
    for (const m of messages) {
      // Posted after all, though no answer said so.
      const mine = unsent.get(m.id);
      if (mine) await this.sent(mine, placeOfMessage(m.ciphertext));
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

  /** Opens a message and keeps it, apart when its sealed id, channel or
   * thread is not where the server lists it. */
  private async openFresh(
    channelId: string,
    trust: ChannelTrust,
    state: ClientState | undefined,
    m: Listed,
  ) {
    const where = { channelId, trust, state };
    const fresh = await this.opening.fresh(where, m.ciphertext, decodePayload);
    if (!fresh) return undefined;
    const { value: payload, sender } = fresh;
    const misplaced =
      payload.id !== m.id ||
      payload.channelId !== channelId ||
      payload.threadRootId !== (m.threadRootId ?? null);
    if (!misplaced) await this.anonymous.keepKeys(payload, placeOfMessage(m.ciphertext));
    await this.keep({ channelId, messageId: m.id, payload, sender }, misplaced);
    return { payload, sender, state: fresh.state, misplaced: misplaced || undefined };
  }
}
