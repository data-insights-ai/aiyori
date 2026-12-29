// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The server in memory for the crypto tests, with the rules of the
// encryption module: its groups' (groups.ts), messages only in the
// current epoch without strays, a backup kept per generation once per
// dedupe key (backup.ts), and the last-resort KeyPackage of a device kept.
import * as account from '../account';
import { problemType } from '../../../../api/problem';
import { toBase64 } from '../bytes';
import { Client } from '../client';
import {
  Conflict,
  type NewCommit,
  type PasskeyWrap,
  Refused,
  type Roster,
  type Server,
  type ServerDevice,
  type ServerEntry,
  type ServerKeys,
} from '../server';
import { MemoryStore } from '../store';
import { type AnonymousPoll, type BallotBox, addPoll, anonymousPolls } from './anonymous';
import * as backupKeys from './backup';
import { type ListedBallot, castBallot } from './ballots';
import * as groups from './groups';
import type { Group } from './groups';
import { prfOf } from './made';

export { prfOf, text } from './made';

type Device = ServerDevice & { revoked?: boolean; revocation?: Uint8Array };

/** What the server holds, shared by every person's view of it. */
export class World {
  readonly keys = new Map<string, ServerKeys>();
  readonly entries = new Map<string, (ServerEntry & { dedupe: string })[]>();
  readonly renewals = new Map<string, string>();
  readonly devices = new Map<string, Device>();
  readonly packages = new Map<string, Uint8Array[]>();
  readonly lastResort = new Map<string, Uint8Array>();
  readonly groups = new Map<string, Group>();
  readonly members = new Map<string, Set<string>>();
  readonly welcomes: { id: string; deviceId: string; channelId: string; welcome: Uint8Array }[] =
    [];
  readonly messages: {
    id: string;
    channelId: string;
    authorId: string;
    threadRootId?: string;
    ciphertext: Uint8Array;
    epoch: number;
  }[] = [];
  /** Sealed polls' ballots by poll, one per voter. */
  readonly ballots = new Map<string, ListedBallot[]>();
  /** Anonymous sealed polls, and the boxes of the keys made for them. */
  readonly anonymousPolls = new Map<string, AnonymousPoll>();
  readonly ballotBoxes = new Map<string, BallotBox>();
  readonly recovered: string[] = [];
  /** Devices the roster leaves out, as a lying server would. */
  readonly hidden = new Set<string>();
  /** Entries a backup keeps per generation. */
  maxEntries = 20000;
  /** Fails the next commit with a 500 after storing it, as a server
   * that crashed before it answered. */
  crashAfterCommit = false;
  /** Who had which commit skipped. */
  readonly skips: { channelId: string; epoch: number; by: string }[] = [];

  /** The server as one person sees it. */
  as(userId: string): Server {
    return Object.assign(new PersonServer(this, userId), anonymousPolls(this, userId));
  }

  strays(channelId: string): string[] {
    const g = this.groups.get(channelId);
    const members = this.members.get(channelId) ?? new Set();
    return [...(g?.seats ?? [])].filter((id) => {
      const d = this.devices.get(id);
      return !d || d.revoked === true || !members.has(d.userId);
    });
  }
}

/** What a call does, as a promise: its refusal a rejection. */
function later<T>(run: () => T): Promise<T> {
  try {
    return Promise.resolve(run());
  } catch (e) {
    return Promise.reject(e instanceof Error ? e : new Error(String(e)));
  }
}

class PersonServer implements Omit<Server, keyof ReturnType<typeof anonymousPolls>> {
  constructor(
    private readonly w: World,
    private readonly me: string,
  ) {}

  private member(channelId: string) {
    if (!this.w.members.get(channelId)?.has(this.me))
      throw new Refused(404, 'channel', problemType('not-found'));
  }

  private own(deviceId: string) {
    const d = this.w.devices.get(deviceId);
    if (!d || d.revoked || d.userId !== this.me) throw new Refused(404, 'device');
    return d;
  }

  private myKeys() {
    const k = this.w.keys.get(this.me);
    if (!k) throw new Refused(404, 'keys');
    return k;
  }

  keys() {
    return Promise.resolve(this.w.keys.get(this.me));
  }

  setUpKeys(k: Parameters<Server['setUpKeys']>[0]) {
    if (!k.reset && this.w.keys.has(this.me)) return Promise.reject(new Conflict('keys exist'));
    this.w.keys.set(this.me, {
      identityKey: k.identityKey,
      recovery: k.recovery,
      passkeys: [k.passkey],
      generation: 1,
    });
    this.w.entries.set(this.me, []);
    for (const d of this.w.devices.values()) if (d.userId === this.me) d.revoked = true;
    return Promise.resolve();
  }

  startRenewal() {
    return backupKeys.startRenewal(this.w, this.me, this.myKeys());
  }

  rotate(r: Parameters<Server['rotate']>[0]) {
    return backupKeys.rotate(this.w, this.me, this.myKeys(), r);
  }

  addPasskey(p: PasskeyWrap) {
    this.myKeys().passkeys.push(p);
    return Promise.resolve();
  }

  removePasskey(credentialId: Uint8Array) {
    const k = this.myKeys();
    if (k.passkeys.length <= 1) return Promise.reject(new Conflict('the last passkey'));
    k.passkeys = k.passkeys.filter((p) => toBase64(p.credentialId) !== toBase64(credentialId));
    return Promise.resolve();
  }

  reportRecovered(method: 'passkey' | 'recoveryCode') {
    this.w.recovered.push(`${this.me}:${method}`);
    return Promise.resolve();
  }

  addEntry(e: Parameters<Server['addEntry']>[0]) {
    return backupKeys.addEntry(this.w, this.me, this.myKeys(), e);
  }

  entries(cursor?: string) {
    const all = this.w.entries.get(this.me) ?? [];
    const from = Number(cursor ?? 0);
    const items = all
      .slice(from, from + 2)
      .map((e) => ({ generation: e.generation, data: e.data }));
    return Promise.resolve(from + 2 < all.length ? { items, next: String(from + 2) } : { items });
  }

  pruneEntries(before: number) {
    this.w.entries.set(
      this.me,
      (this.w.entries.get(this.me) ?? []).filter((e) => e.generation >= before),
    );
    return Promise.resolve();
  }

  registerDevice(d: { name: string; signatureKey: Uint8Array; certificate: Uint8Array }) {
    this.myKeys();
    const device = {
      id: crypto.randomUUID(),
      userId: this.me,
      signatureKey: d.signatureKey,
      certificate: d.certificate,
    };
    this.w.devices.set(device.id, device);
    return Promise.resolve(device);
  }

  removeDevice(deviceId: string, revocation: Uint8Array) {
    const d = this.own(deviceId);
    d.revoked = true;
    d.revocation = revocation;
    this.w.packages.delete(deviceId);
    this.w.lastResort.delete(deviceId);
    return Promise.resolve();
  }

  addKeyPackages(deviceId: string, packages: Uint8Array[], lastResort?: Uint8Array) {
    this.own(deviceId);
    const kept = [...(this.w.packages.get(deviceId) ?? []), ...packages];
    this.w.packages.set(deviceId, kept);
    if (lastResort) this.w.lastResort.set(deviceId, lastResort);
    return Promise.resolve(kept.length);
  }

  group(channelId: string): Promise<Roster | undefined> {
    this.member(channelId);
    const g = this.w.groups.get(channelId);
    if (!g) return Promise.resolve(undefined);
    const members = [...(this.w.members.get(channelId) ?? [])].map((userId) => ({
      userId,
      identityKey: this.w.keys.get(userId)?.identityKey,
      devices: [...this.w.devices.values()]
        .filter((d) => d.userId === userId && !d.revoked && !this.w.hidden.has(d.id))
        .map((d) => ({ ...d, inGroup: g.seats.has(d.id) })),
    }));
    // Every member's device revoked with a signature, in the group or not.
    const listed = this.w.members.get(channelId) ?? new Set<string>();
    const revoked = [...this.w.devices.values()].flatMap((d) =>
      d.revoked && d.revocation && listed.has(d.userId) ? [{ ...d, revocation: d.revocation }] : [],
    );
    return Promise.resolve({
      generation: g.generation,
      ...(g.started ? { started: g.started } : {}),
      skipped: g.skipped,
      reported: g.reports.length > 0,
      epoch: g.epoch,
      groupInfo: g.groupInfo,
      members,
      strays: this.w.strays(channelId),
      revoked,
    });
  }

  createGroup(channelId: string, deviceId: string, groupInfo: Uint8Array) {
    this.member(channelId);
    this.own(deviceId);
    return later(() => {
      groups.create(this.w, channelId, deviceId, groupInfo);
    });
  }

  resetGroup(channelId: string, deviceId: string, groupInfo: Uint8Array) {
    this.member(channelId);
    this.own(deviceId);
    return later(() => {
      groups.reset(this.w, channelId, { userId: this.me, deviceId }, groupInfo);
    });
  }

  commits(channelId: string, since: number, generation?: number) {
    this.member(channelId);
    const kept = groups.commitsOf(this.w.groups.get(channelId), generation);
    return Promise.resolve(kept.filter((c) => c.epoch >= since).slice(0, 2));
  }

  postCommit(channelId: string, c: NewCommit) {
    this.member(channelId);
    this.own(c.deviceId);
    return later(() => {
      const epoch = groups.commit(this.w, channelId, this.me, c);
      if (this.w.crashAfterCommit) {
        this.w.crashAfterCommit = false;
        throw new Error('500 after storing');
      }
      return epoch;
    });
  }

  skipCommit(channelId: string, epoch: number, deviceId: string) {
    this.member(channelId);
    this.own(deviceId);
    this.w.skips.push({ channelId, epoch, by: this.me });
    return later(() => groups.skip(this.w, channelId, epoch, { userId: this.me, deviceId }));
  }

  claimKeyPackages(channelId: string, deviceIds: string[]) {
    this.member(channelId);
    return Promise.resolve(
      deviceIds.flatMap((deviceId) => {
        const keyPackage =
          this.w.packages.get(deviceId)?.shift() ?? this.w.lastResort.get(deviceId);
        return keyPackage ? [{ deviceId, keyPackage }] : [];
      }),
    );
  }

  welcomes(deviceId: string) {
    this.own(deviceId);
    return Promise.resolve(this.w.welcomes.filter((x) => x.deviceId === deviceId));
  }

  deleteWelcome(deviceId: string, id: string) {
    this.own(deviceId);
    const at = this.w.welcomes.findIndex((x) => x.deviceId === deviceId && x.id === id);
    if (at >= 0) this.w.welcomes.splice(at, 1);
    return Promise.resolve();
  }

  postSealed(channelId: string, m: Parameters<Server['postSealed']>[1]) {
    this.member(channelId);
    const posted = this.w.messages.find((x) => x.id === m.id);
    if (posted) {
      if (posted.authorId !== this.me || posted.channelId !== channelId)
        return Promise.reject(new Conflict('id taken'));
      return Promise.resolve({ id: m.id, ciphertext: posted.ciphertext });
    }
    const g = this.w.groups.get(channelId);
    if (!g || g.epoch !== m.epoch || this.w.strays(channelId).length > 0)
      return Promise.reject(new Conflict('stale epoch'));
    this.w.messages.push({
      id: m.id,
      channelId,
      authorId: this.me,
      ...(m.threadRootId ? { threadRootId: m.threadRootId } : {}),
      ciphertext: m.ciphertext,
      epoch: m.epoch,
    });
    addPoll(this.w, m.id, m.sealedPoll);
    return Promise.resolve({ id: m.id });
  }

  castBallot(pollId: string, b: Parameters<Server['castBallot']>[1]) {
    return later(() => {
      castBallot(this.w, this.me, pollId, b);
    });
  }
}

/** A device of a person, with its own store, backing up to the person's
 * backup as the engine does. */
export async function enroll(
  server: Server,
  p: {
    userId: string;
    identitySignKey: Uint8Array;
    backup: account.BackupKey;
    name: string;
    store?: MemoryStore;
  },
) {
  return Client.enroll({
    server,
    store: p.store ?? new MemoryStore(),
    userId: p.userId,
    identitySignKey: p.identitySignKey,
    name: p.name,
    backup: {
      message: (m) => account.remember(server, p.backup, m),
      ballot: (k) => account.rememberBallot(server, p.backup, k),
      document: (s) => account.rememberSnapshot(server, p.backup, s),
      pins: {
        read: () => account.backedUpPins(server, p.backup),
        write: (pins) => account.rememberPins(server, p.backup, pins),
      },
      people: {
        read: (channelId) => account.backedUpPeople(server, p.backup, channelId),
        write: (channelId, people) => account.rememberPeople(server, p.backup, channelId, people),
      },
    },
  });
}

/** A person with keys set up and one enrolled device. */
export async function person(w: World, name: string) {
  const userId = crypto.randomUUID();
  const server = w.as(userId);
  const prf = prfOf();
  const keys = await account.setUp(server, prf, false);
  const store = new MemoryStore();
  const device = await enroll(server, {
    userId,
    identitySignKey: keys.identity.signKey,
    backup: keys.backup,
    name,
    store,
  });
  await device.trust.pinSelf(userId, keys.identity.publicKey);
  return { userId, server, prf, keys, device, store };
}

/** The messages of a channel as the server lists them to a reader. */
export const listed = (w: World, channelId: string) =>
  w.messages.filter((m) => m.channelId === channelId);

/** Another device of a person, by their recovery code, and their backup. */
export async function restored(p: Awaited<ReturnType<typeof person>>) {
  const { userId, server, keys } = p;
  const opened = await account.recover(server, { code: keys.code });
  const { identity, backup } = opened;
  const as = { userId, identitySignKey: identity.signKey, backup, name: 'phone' };
  const device = await enroll(server, as);
  return { opened, device };
}
