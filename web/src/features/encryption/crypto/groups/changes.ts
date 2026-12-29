// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Who is in a channel's group, as the group's own commits say it
// (docs/explanation/encryption.md, "Membership"): a person comes in only by a member's add,
// which the member's device commits on the member's explicit action, and
// their further devices then join or are added. Each commit's adds and
// removes are checked against what this device trusts and kept as the
// channel's log ("Ada added Bob"), so the reader sees who changed the group
// from the commit itself, never from the server's word. A commit that
// breaks the rules is processed (the group must go on) but flagged; a
// person who joined without an add stays a stranger, whom this device
// commits out before it writes.
import type { ClientState } from 'ts-mls';

import { type ChannelTrust, type Ended, ended, noteLeft } from '../trust';
import { sameBytes } from '../bytes';
import * as mls from '../mls';
import { type Store, getJson, putJson } from '../store';

/** A change of the group's members as a commit made it. */
export interface Change {
  epoch: number;
  /** The person whose device committed; undefined for a device that
   * joined by itself. */
  by: string | undefined;
  kind: 'added' | 'removed' | 'joined';
  userId: string;
  deviceId: string;
  /** The change kept the rules; false: flagged for the reader. */
  allowed: boolean;
}

/** The changes a log keeps per channel, newest last. */
const logged = 200;

/** Whether a person is in a channel's group, and how often that changed:
 * the higher count wins, so an older record served again changes nothing. */
export type PeopleRecords = Record<string, { in: boolean; n: number }>;

/** Where the people a device keeps of each channel meet the person's other
 * devices: a further device of the person that joins by itself takes them
 * from there, never from the tree it joins, which may hold a device the
 * server slipped in. */
export interface PeopleBackup {
  /** Every entry for the channel, in any order. */
  read: (channelId: string) => Promise<PeopleRecords[]>;
  write: (channelId: string, people: PeopleRecords) => Promise<void>;
}

/** Merges records person by person: the higher count wins; at one count,
 * out wins, so a replay or a race takes nobody in. */
export function mergePeople(into: PeopleRecords, from: PeopleRecords): PeopleRecords {
  const out = { ...into };
  for (const [userId, r] of Object.entries(from)) {
    const have = out[userId];
    if (!have || r.n > have.n || (r.n === have.n && !r.in)) out[userId] = r;
  }
  return out;
}

/** Whether the leaves hold this very one: a leaf in its place with another
 * key is another. */
const holds = (leaves: mls.Leaf[], l: mls.Leaf) =>
  leaves.some(
    (x) =>
      x.leaf === l.leaf &&
      x.userId === l.userId &&
      x.deviceId === l.deviceId &&
      sameBytes(x.signatureKey, l.signatureKey),
  );

/** What a commit made from an epoch may change, by who made it (undefined
 * for a device that joined by itself) and who was in the group before. */
function rulesOf(
  trust: Pick<ChannelTrust, 'leaf' | 'knewEnded'>,
  c: { committer: mls.Leaf | undefined; epoch: number; left: Ended; people: ReadonlySet<string> },
) {
  const { committer, epoch, people } = c;
  const nobody = (l: mls.Leaf) => trust.leaf(l) === 'none';
  const wasIn = (u: string) => people.has(u) || epoch < (c.left[u] ?? 0);
  const member =
    committer !== undefined && people.has(committer.userId) && trust.leaf(committer) === 'trusted';
  // The committer's trust may have ended since, if this device ever
  // verified them: an add made before broke no rule.
  const wasMember =
    committer !== undefined &&
    wasIn(committer.userId) &&
    trust.leaf(committer, 0) === 'trusted' &&
    !trust.knewEnded(committer, epoch);
  const owns = (l: mls.Leaf) =>
    committer !== undefined && committer.userId === l.userId && !nobody(committer);
  return {
    // A member's add is the member's invitation; a device that joins by
    // itself needs its person in and no revocation before. Neither lets in
    // a leaf that is not the device it names. A device that lost the trust
    // only later is committed out, but its join broke no rule.
    letsIn: (l: mls.Leaf) =>
      !nobody(l) &&
      (committer === undefined ? wasIn(l.userId) && !trust.knewEnded(l, epoch) : member),
    mayAdd: (l: mls.Leaf) => wasMember && !nobody(l),
    // Only who this device knew as gone was out then: people also lacks
    // someone whose add it did not take, though they were in the group.
    mayRemove: (l: mls.Leaf) =>
      trust.leaf(l) !== 'trusted' ||
      (!people.has(l.userId) && c.left[l.userId] !== undefined) ||
      owns(l),
  };
}

const noPeopleBackup: PeopleBackup = {
  read: () => Promise.resolve([]),
  write: () => Promise.resolve(),
};

export class Changes {
  constructor(
    private readonly store: Store,
    private readonly backup: PeopleBackup = noPeopleBackup,
  ) {}

  /** The people this device keeps of the channel, or else those the
   * person's other devices keep, by the newest record of each person;
   * empty when none was in it. */
  async known(channelId: string): Promise<Set<string>> {
    const own = await this.people(channelId);
    if (own.size > 0) return own;
    const merged = await this.pulled(channelId);
    return new Set(Object.keys(merged).filter((u) => merged[u]?.in));
  }

  /** This device's records merged with the backup's. */
  private async pulled(channelId: string): Promise<PeopleRecords> {
    let records = (await getJson<PeopleRecords>(this.store, `peopleRecords:${channelId}`)) ?? {};
    for (const r of await this.backup.read(channelId)) records = mergePeople(records, r);
    return records;
  }

  /** The people in the channel's group: added by a member, or in it when
   * this device joined. */
  async people(channelId: string): Promise<Set<string>> {
    return new Set((await getJson<string[]>(this.store, `people:${channelId}`)) ?? []);
  }

  /** Sets the people of the channel; who came in or went out raises
   * their count over what the person's devices keep, and the records go
   * to the backup. */
  async setPeople(channelId: string, people: Iterable<string>) {
    const next = new Set(people);
    const before = await this.people(channelId);
    await putJson(this.store, `people:${channelId}`, [...next]);
    const changed = [...new Set([...next, ...before])].filter((u) => next.has(u) !== before.has(u));
    if (changed.length === 0) return;
    const records = await this.pulled(channelId);
    for (const u of changed) records[u] = { in: next.has(u), n: (records[u]?.n ?? 0) + 1 };
    await putJson(this.store, `peopleRecords:${channelId}`, records);
    await this.backup.write(channelId, records);
  }

  /** Takes out the people who are no members of the channel any more, and
   * keeps by which epoch of the group each left. */
  async leave(
    channelId: string,
    members: ReadonlySet<string>,
    at: { group: string; epoch: number },
  ) {
    const people = [...(await this.people(channelId))];
    const left = people.filter((u) => !members.has(u));
    await noteLeft(this.store, `leftBy:${at.group}`, left, at.epoch);
    if (left.length === 0) return;
    await this.setPeople(
      channelId,
      people.filter((u) => members.has(u)),
    );
  }

  /** The channel's log of changes, newest last. */
  async log(channelId: string): Promise<Change[]> {
    return (await getJson<Change[]>(this.store, `log:${channelId}`)) ?? [];
  }

  async record(channelId: string, changes: Change[]) {
    if (changes.length === 0) return;
    const log = [...(await this.log(channelId)), ...changes].slice(-logged);
    await putJson(this.store, `log:${channelId}`, log);
  }

  /** Processes a commit and checks what it changed, by the leaves before
   * and after: a device added by a member (someone in before this commit,
   * from a device trusted now) brings its person in; a device that joined
   * by itself must be a device of someone in then, its trust not ended by
   * then as far as this device can tell (ended.ts); a removed device must be one
   * not trusted now (revoked, its owner gone or their key changed), one of
   * a person this device knew had left, or the committer's own. A leaf that only names a device (ChannelTrust.leaf:
   * none) is no member and owns nothing. A stranger's add brings nobody
   * in, so one slipped in cannot vouch for the next; nor does the add of a
   * member whose trust ended since, though it is not flagged: when it
   * ended is the server's word. */
  async process(
    channelId: string,
    p: {
      trust: Pick<ChannelTrust, 'leaf' | 'knewEnded'>;
      state: ClientState;
      commit: Uint8Array;
      /** The GroupInfo its committer posted, which must state the group
       * the commit leads to (checked before anything is recorded). */
      stated: Uint8Array;
      ctx: Parameters<typeof mls.processCommit>[0];
    },
  ): Promise<ClientState> {
    const before = mls.leaves(p.state);
    const epoch = Number(mls.epoch(p.state));
    const generation = mls.groupGeneration(p.state);
    const done = await mls.processCommit(p.ctx, p.state, p.commit);
    if (!mls.removed(done.state) && !mls.sameContext(p.stated, done.state))
      throw new Error('the GroupInfo posted with the commit states another group');
    const after = mls.leaves(done.state);
    const people = await this.people(channelId);
    const committer = before.find((l) => l.leaf === done.committer);
    const by = committer?.userId;
    const left = await ended(this.store, `leftBy:${mls.groupIdOf(channelId, generation)}`);
    const rules = rulesOf(p.trust, { committer, epoch, left, people: new Set(people) });
    const changes: Change[] = [];
    for (const l of after.filter((x) => !holds(before, x))) {
      const kind = by === undefined ? 'joined' : 'added';
      const enters = rules.letsIn(l);
      if (enters && (by === undefined || people.has(l.userId))) continue;
      if (enters) people.add(l.userId);
      const allowed = enters || rules.mayAdd(l);
      changes.push({ epoch, by, kind, userId: l.userId, deviceId: l.deviceId, allowed });
    }
    for (const l of before.filter((x) => !holds(after, x))) {
      const allowed = rules.mayRemove(l);
      changes.push({ epoch, by, kind: 'removed', userId: l.userId, deviceId: l.deviceId, allowed });
    }
    await this.setPeople(channelId, people);
    await this.record(channelId, changes);
    return done.state;
  }
}
