// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a device trusts, kept in its store and in the key backup
// (docs/explanation/encryption.md, "Trust"): identity keys as first seen (pins, trust on
// first use), whether the reader compared fingerprints, whose key changed
// since, the device keys each pinned key revoked, and per channel every
// device whose certificate it verified, with the epochs it was trusted
// in. The server's word ends no trust: a device stays trusted until its
// owner's key revokes it, its owner leaves the channel or their key changes.
import type { MlsContext } from 'ts-mls';

import { fromBase64, toBase64 } from '../bytes';
import {
  type Certified,
  type Known,
  type Pins as PinMap,
  fingerprint,
  knownAuthentication,
  pin,
  revoked,
  trustedDevices,
} from './identity';
import { contextOf } from '../mls';
import { type Ended, noteEnded } from './ended';
import { type LeafKey, type Seen, type Settled, type Standing, standing } from './leaf';
import { type Leaving, endTrust, leavingOf } from './leaving';
import { type PinBackup, type PinRecord, type PinRecords, mergePins, noPinBackup } from './pins';
import type { Roster } from '../server';
import { type Store, getJson, putJson } from '../store';

/** What a client trusts in one channel's group. */
export interface ChannelTrust {
  /** The devices trusted now. */
  current: Known;
  /** For adding devices and joining: checks against current alone. */
  now: MlsContext;
  /** What a leaf of the group is in an epoch, or now when none is given. */
  leaf: (l: LeafKey, epoch?: number) => Standing;
  /** Whether this device knew the trust in the leaf's key as ended, by a
   * revocation or its owner's changed identity key, before the commit made
   * from an epoch: only then did that commit come after it for sure. */
  knewEnded: (l: LeafKey, epoch: number) => boolean;
  /** The same as leaf for an epoch of another generation of the channel's group:
   * who only left since counts as that group's own record has them. */
  earlier: (group: string, l: LeafKey, epoch: number) => Promise<Standing>;
  /** Devices whose owner left, to follow on (GroupStates.stayed). */
  leaving: Leaving[];
}

/** A person this device knows the identity key of. */
export interface Person {
  userId: string;
  fingerprint: string;
  /** The reader compared the fingerprint with the person. */
  verified: boolean;
}

type Keys = Record<string, string>;
type Revoked = { key: string; keys: string[] };

export class Trust {
  constructor(
    private readonly store: Store,
    /** The pins of the person's other devices. */
    private readonly backup: PinBackup = noPinBackup,
  ) {}

  private async keys(name: 'pins' | 'changed' | 'verified' | 'accepted'): Promise<Keys> {
    return (await getJson<Keys>(this.store, name)) ?? {};
  }

  private async seen(channelId: string) {
    return (await getJson<Record<string, Seen>>(this.store, `seen:${channelId}`)) ?? {};
  }

  private async records(): Promise<PinRecords> {
    const [pins, verified, accepted, revoked] = await Promise.all([
      this.keys('pins'),
      this.keys('verified'),
      this.keys('accepted'),
      this.revoked(),
    ]);
    return Object.fromEntries(
      Object.entries(pins).map(([u, key]) => [
        u,
        {
          key,
          verified: verified[u] === key,
          accepted: Number(accepted[u] ?? 0),
          // A revocation counts only under the key that made it.
          revoked: revoked[u]?.key === key ? revoked[u].keys : [],
        },
      ]),
    );
  }

  /** The signature keys each person's pinned key revoked, by that key. */
  private async revoked() {
    return (await getJson<Record<string, Revoked>>(this.store, 'revoked')) ?? {};
  }

  private async save(records: PinRecords) {
    const of = (f: (r: PinRecord) => string | undefined) =>
      Object.fromEntries(
        Object.entries(records).flatMap(([u, r]) => {
          const v = f(r);
          return v === undefined ? [] : [[u, v]];
        }),
      );
    await putJson(
      this.store,
      'pins',
      of((r) => r.key),
    );
    // A comparison counts only for the key it was made for.
    await putJson(
      this.store,
      'verified',
      of((r) => (r.verified ? r.key : undefined)),
    );
    await putJson(
      this.store,
      'accepted',
      of((r) => String(r.accepted)),
    );
    const revoked = Object.entries(records).map(([u, r]) => [
      u,
      { key: r.key, keys: r.revoked ?? [] },
    ]);
    await putJson(this.store, 'revoked', Object.fromEntries(revoked));
  }

  /** Merges pins entries of the key backup, in any order, into this
   * device's (mergePins): a conflicting key shows as changed, for the
   * person to compare. The person's own key comes from the identity entry
   * alone (pinSelf). */
  async restore(entries: readonly PinRecords[]) {
    const self = await getJson<string>(this.store, 'self');
    let pins = await this.records();
    const changed = await this.keys('changed');
    for (const e of entries) {
      const merged = mergePins(
        pins,
        Object.fromEntries(Object.entries(e).filter(([u]) => u !== self)),
      );
      pins = merged.pins;
      Object.assign(changed, merged.conflicts);
    }
    await this.save(pins);
    await putJson(
      this.store,
      'changed',
      Object.fromEntries(Object.entries(changed).filter(([u, k]) => pins[u]?.key !== k)),
    );
  }

  /** Pins the person's own identity key from the key backup, compared; it
   * goes into no pins entry. */
  async pinSelf(userId: string, key: Uint8Array) {
    await putJson(this.store, 'self', userId);
    const pins = await this.records();
    const before = pins[userId];
    const k = toBase64(key);
    pins[userId] = {
      key: k,
      verified: true,
      accepted: 0,
      revoked: before?.key === k ? (before.revoked ?? []) : [],
    };
    await this.save(pins);
  }

  /** Takes in what the person's other devices pinned since. */
  private async pull() {
    await this.restore(await this.backup.read());
  }

  /** Hands every pin but the person's own to the backup. */
  private async push() {
    const self = await getJson<string>(this.store, 'self');
    await this.backup.write(
      Object.fromEntries(Object.entries(await this.records()).filter(([u]) => u !== self)),
    );
  }

  /** People whose identity key changed since this device first saw it,
   * with the new key's fingerprint for the reader to compare with them;
   * their devices are not trusted until accept. */
  async changed(): Promise<{ userId: string; fingerprint: string }[]> {
    return Promise.all(
      Object.entries(await this.keys('changed')).map(async ([userId, key]) => ({
        userId,
        fingerprint: await fingerprint(fromBase64(key)),
      })),
    );
  }

  /** The people this device pinned, but the reader. */
  async people(self: string): Promise<Person[]> {
    const verified = await this.keys('verified');
    return Promise.all(
      Object.entries(await this.keys('pins'))
        .filter(([userId]) => userId !== self)
        .map(async ([userId, key]) => ({
          userId,
          fingerprint: await fingerprint(fromBase64(key)),
          verified: verified[userId] === key,
        })),
    );
  }

  /** Marks a person's pinned key compared, by the fingerprint the reader
   * was shown; IdentityMoved when it is not the pinned key's, also after
   * another device of the person accepted a newer one. */
  async verify(userId: string, shown: string) {
    await this.pull();
    const pins = await this.records();
    const pinned = pins[userId];
    if (!pinned || (await fingerprint(fromBase64(pinned.key))) !== shown)
      throw new IdentityMoved(userId);
    pins[userId] = { ...pinned, verified: true };
    await this.save(pins);
    await this.push();
  }

  /** Trusts a person's changed identity key, given by the fingerprint the
   * reader was shown and compared. It refuses (IdentityMoved) when the key
   * changed again since: the reader sees the new one and compares it. */
  async accept(userId: string, shown: string) {
    await this.pull();
    const changed = await this.keys('changed');
    const key = changed[userId];
    if (key === undefined || (await fingerprint(fromBase64(key))) !== shown)
      throw new IdentityMoved(userId);
    const pins = await this.records();
    pins[userId] = { key, verified: true, accepted: (pins[userId]?.accepted ?? 0) + 1 };
    await this.save(pins);
    await putJson(
      this.store,
      'changed',
      Object.fromEntries(Object.entries(changed).filter(([u]) => u !== userId)),
    );
    await this.push();
  }

  private async channel(
    channelId: string,
    seen: Record<string, Seen>,
    current: Known,
    settled: Settled & { since: Ended; intact: (s: Seen) => boolean },
  ): Promise<ChannelTrust> {
    const save = () => putJson(this.store, `seen:${channelId}`, seen);
    await save();
    return {
      leaving: leavingOf(seen, save),
      current,
      now: await contextOf(knownAuthentication(current)),
      leaf: (l, epoch) => standing(seen, settled, l, epoch),
      knewEnded: (l, epoch) =>
        epoch >= (settled.since[`${l.userId}:${toBase64(l.signatureKey)}`] ?? Infinity),
      earlier: async (group, l, epoch) => {
        const now = standing(seen, settled, l);
        const was = now === 'untrusted' ? await this.seen(group) : {};
        const device = Object.hasOwn(was, l.deviceId) ? was[l.deviceId] : undefined;
        return device && settled.intact(device) ? standing(was, settled, l, epoch) : now;
      },
    };
  }

  /** Trusts this device itself in a group it makes, before any roster. */
  async self(channelId: string, userId: string, deviceId: string, signatureKey: Uint8Array) {
    const d = { userId, signatureKey: toBase64(signatureKey) };
    const pin = (await this.keys('pins'))[userId];
    return this.channel(
      channelId,
      { [deviceId]: { ...d, current: true, through: 0, pin } },
      new Map([[deviceId, d]]),
      { people: new Set(), revoked: new Set(), since: {}, intact: () => false },
    );
  }

  /** Pins identity keys seen the first time and notes the changed ones;
   * it returns the people with a changed key. */
  private async pinRoster(roster: Roster): Promise<{ pins: PinMap; doubted: Set<string> }> {
    // Someone new to this device may be pinned on another already.
    const known = await this.keys('pins');
    if (roster.members.some((m) => m.identityKey && known[m.userId] === undefined))
      await this.pull();
    const pins: PinMap = new Map(Object.entries(await this.keys('pins')));
    const fresh = pin(pins, roster);
    if (fresh.length > 0) {
      const records = await this.records();
      for (const u of fresh) records[u] = { key: pins.get(u) ?? '', verified: false, accepted: 0 };
      await this.save(records);
      await this.push();
    }
    // The warning always names the newest key: one that changes again
    // after it was shown cannot be accepted unseen.
    const changed = await this.keys('changed');
    for (const m of roster.members) {
      if (!m.identityKey) continue;
      const key = toBase64(m.identityKey);
      if (pins.get(m.userId) !== key) changed[m.userId] = key;
    }
    await putJson(this.store, 'changed', changed);
    return { pins, doubted: new Set(Object.keys(changed)) };
  }

  /** The signature keys ("user:key") their owner's pinned identity key
   * revoked, verified from the roster and kept with the pin and in the key
   * backup: a server that later leaves one out gets it trusted nowhere. */
  private async revocations(roster: Roster, pins: PinMap): Promise<Set<string>> {
    const records = await this.records();
    const kept = new Map<PinRecord, Set<string>>(); // as sets: the lists may be long
    for (const d of roster.revoked) {
      const key = pins.get(d.userId);
      const record = records[d.userId];
      if (!key || record?.key !== key) continue;
      const sigs = kept.get(record) ?? new Set(record.revoked);
      kept.set(record, sigs);
      const sig = toBase64(d.signatureKey);
      if (sigs.has(sig)) continue;
      if (await revoked(fromBase64(key), d.userId, d.signatureKey, d.revocation)) sigs.add(sig);
    }
    const grown = [...kept].filter(([r, sigs]) => sigs.size > (r.revoked?.length ?? 0));
    if (grown.length > 0) {
      for (const [r, sigs] of grown) r.revoked = [...sigs];
      await this.save(records);
      await this.push();
    }
    return new Set(
      Object.entries(records).flatMap(([u, r]) =>
        r.key === pins.get(u) ? (r.revoked ?? []).map((sig) => `${u}:${sig}`) : [],
      ),
    );
  }

  /** Checks a channel's roster: pins identity keys seen the first time,
   * verifies the devices against the pins, and ends the trust in a device
   * only when its owner's key revoked it, its owner left or their key
   * changed (leaving.ts). A device the roster merely leaves out stays trusted. */
  async of(channelId: string, roster: Roster, reached = roster.epoch): Promise<ChannelTrust> {
    const upTo = Math.min(roster.epoch, reached);
    const { pins, doubted } = await this.pinRoster(roster);
    const members = new Set(roster.members.map((m) => m.userId));
    const gone = await this.revocations(roster, pins);
    const sound = (d: Certified) =>
      !doubted.has(d.userId) && !gone.has(`${d.userId}:${d.signatureKey}`);
    const stays = (d: Certified) => members.has(d.userId) && sound(d);
    const seen = await this.seen(channelId);
    const underPin = (s: Seen) => s.pin !== undefined && s.pin === pins.get(s.userId);
    const intact = (s: Seen) => sound(s) && underPin(s);
    const current: Known = new Map(
      Object.entries(seen)
        .filter(([, s]) => s.current && underPin(s) && stays(s))
        .map(([id, s]) => [id, { userId: s.userId, signatureKey: s.signatureKey }]),
    );
    for (const [id, d] of await trustedDevices(roster, pins)) {
      // A device id that comes back with another owner or key is another
      // device: what was trusted of the old one ends.
      if (stays(d)) current.set(id, d);
    }
    endTrust(seen, current, {
      epoch: roster.epoch,
      reached,
      intact,
      member: (userId) => members.has(userId),
    });
    for (const [id, d] of current) {
      const before = seen[id];
      const same =
        before?.userId === d.userId && before.signatureKey === d.signatureKey && underPin(before);
      seen[id] = {
        ...d,
        current: true,
        through: Math.max(upTo, same ? before.through : 0),
        pin: pins.get(d.userId),
      };
    }
    const people = new Set([...members].filter((u) => pins.has(u) && !doubted.has(u)));
    const name = (d: Certified) => `${d.userId}:${d.signatureKey}`;
    const over = Object.values(seen).filter((s) => !intact(s));
    const since = await noteEnded(
      this.store,
      `revokedSince:${channelId}`,
      { over: [...gone, ...over.map(name)], again: [...current.values()].map(name) },
      roster.epoch,
    );
    return this.channel(channelId, seen, current, { people, revoked: gone, since, intact });
  }
}

/** A changed identity key was changed again after the reader was shown it. */
export class IdentityMoved extends Error {
  constructor(userId: string) {
    super(`the identity key of ${userId} changed again: compare the new fingerprint`);
    this.name = 'IdentityMoved';
  }
}
