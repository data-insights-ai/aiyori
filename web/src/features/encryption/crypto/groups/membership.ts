// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A device's place in its channels' groups (docs/adr/0006): it follows each
// group's commits, joins by a welcome or, as a further device of someone in
// the group, by itself, and before it writes adds the new devices of the
// people in the group and commits out every leaf it does not trust now. A
// new person comes in only by invite, on the reader's explicit action.
// Which commits count, every member decides alike (chain.ts); whom it
// trusts, each decides for itself (trust.ts). When the group cannot go on,
// a member starts the channel's next one (restart).
import type { ClientState, MlsContext } from 'ts-mls';

import { fromBase64, toBase64 } from '../bytes';
import { Packages } from '../mls';
import { erasingOnLeave } from './epochSecrets';
import { type Change, Changes } from './changes';
import type { Known, PinBackup } from '../trust';
import * as mls from '../mls';
import { Conflict, Refused, type Roster, type Server } from '../server';
import { type Store, getJson, putJson } from '../store';
import { type ChannelTrust, Trust, trustedLeaf } from '../trust';
import type { PeopleBackup } from './changes';
import { Chain } from './chain';
import { GroupStates } from './states';
import { Stuck, Untrusted } from './groupErrors';
import { peopleOf, welcomed } from './welcomes';

export { Stuck, Untrusted };

/** A group in step with the server, and what this device trusts now. */
export interface Synced {
  state: ClientState;
  roster: Roster;
  trust: ChannelTrust;
  people: Set<string>;
}

/** A commit sent and not answered: kept until the server's list shows
 * whether it was taken, with the changes it makes for the log. */
interface Pending {
  epoch: number;
  commit: string;
  state: string;
  rejected: string;
  changes: Change[];
}

export class Membership {
  readonly trust: Trust;
  readonly changes: Changes;
  readonly packages: Packages;
  readonly states: GroupStates;
  readonly chain: Chain;

  constructor(
    private readonly server: Server,
    private readonly store: Store,
    private readonly device: mls.DeviceKeys,
    backup: { pins?: PinBackup; people?: PeopleBackup } = {},
  ) {
    this.trust = new Trust(store, backup.pins);
    this.changes = new Changes(store, backup.people);
    this.packages = new Packages(server, store, device);
    this.states = new GroupStates(store, this.changes);
    const save = (c: string, s?: ClientState) => this.states.save(c, s);
    this.chain = new Chain(server, this.changes, device.deviceId, save);
  }

  /** Whether the channel has no group yet. */
  async missing(channelId: string) {
    return (await this.server.group(channelId)) === undefined;
  }

  /** Makes the group of a new encrypted channel with this device in it. */
  async create(channelId: string) {
    const t = await this.trust.self(
      channelId,
      this.device.userId,
      this.device.deviceId,
      this.device.publicKey,
    );
    const g = await mls.newGroup(t.now, this.device, channelId);
    await this.server.createGroup(channelId, this.device.deviceId, g.groupInfo);
    await this.joined(channelId, g.state, [this.device.userId]);
  }

  /** A member's reset: the channel's next group, with this device in it.
   * The old group's state is archived to open its messages; the people
   * stay, and the next sync adds their devices. */
  async restart(channelId: string) {
    const roster = await this.server.group(channelId);
    if (!roster) throw new Refused(404, 'group');
    const generation = roster.generation + 1;
    const t = await this.trust.self(
      mls.groupIdOf(channelId, generation),
      this.device.userId,
      this.device.deviceId,
      this.device.publicKey,
    );
    const g = await mls.newGroup(t.now, this.device, channelId, generation);
    await this.server.resetGroup(channelId, this.device.deviceId, g.groupInfo);
    const kept = await this.states.state(channelId);
    if (kept) await this.states.retire(channelId, kept);
    await this.joined(channelId, g.state, await this.changes.people(channelId));
  }

  /** Keeps the group a device joined, with the people in it: those the
   * person's devices knew, or, added by a member, the member's tree. */
  private async joined(channelId: string, state: ClientState, people: Iterable<string>) {
    await this.states.refuseReturning(state);
    await this.changes.setPeople(channelId, [...people, this.device.userId]);
    await this.states.save(channelId, state);
    await putJson(this.store, `joined:${channelId}`, Number(mls.epoch(state)));
  }

  /** Brings the device's state of the channel's group to the server's
   * epoch, joining when it is not in it; undefined when it cannot. */
  async sync(channelId: string): Promise<Synced | undefined> {
    for (let attempt = 0; attempt < 4; attempt++) {
      const roster = await erasingOnLeave(this.store, channelId, () =>
        this.server.group(channelId),
      );
      if (!roster) return undefined;
      const kept = await this.kept(channelId, roster);
      const group = mls.groupIdOf(channelId, roster.generation);
      // Trust ends from the epoch this device reached, never from the one
      // the server claims: without the state, the furthest it processed
      // before (none on a new device), so a revocation seen now counts
      // from there; the group a device joins next starts after it.
      const trust = await this.trust.of(
        group,
        roster,
        kept ? Number(mls.epoch(kept)) : await this.states.reached(group),
      );
      // A person who left the channel is out of its group for good; coming
      // back takes a member's add again.
      const members = new Set(roster.members.map((m) => m.userId));
      const people = await this.changes.people(channelId);
      await this.changes.setPeople(
        channelId,
        [...people].filter((u) => members.has(u)),
      );
      const caught = kept
        ? await this.chain.catchUp(channelId, kept, roster.epoch, trust.current)
        : { state: await this.joinByWelcome(trust, channelId, roster) };
      await this.states.stayed(group, trust.leaving);
      // A skipped commit sets the server's group back: read it again. One
      // this device cannot apply and the server holds: join again.
      if ('skipped' in caught) continue;
      if ('unapplied' in caught) {
        await this.rejoin(trust, channelId, roster);
        continue;
      }
      const { state } = caught;
      if (state && Number(mls.epoch(state)) === roster.epoch)
        return { state, roster, trust, people: await this.changes.people(channelId) };
      // Removed while away: the next pass takes a welcome waiting first.
      if (state || kept) continue;
      if ((await this.joinExternally(trust.now, channelId, roster)) === 'no') return undefined;
    }
    return undefined;
  }

  /** Joins again from the server's GroupInfo after a commit this device
   * cannot apply; while that cannot be joined either, it waits (Stuck) for
   * the members' reports to have the commit skipped. */
  private async rejoin(trust: ChannelTrust, channelId: string, roster: Roster) {
    const again = await this.joinExternally(trust.now, channelId, roster).catch(() => 'no');
    if (again === 'no') throw new Stuck(channelId, roster.epoch);
  }

  /** The kept state while on the server's chain. One of an earlier
   * generation is archived; one off the chain stays until the device has
   * joined again, if no device that left comes back (refuseReturning). */
  private async kept(channelId: string, roster: Roster) {
    const kept = await this.settled(channelId);
    if (!kept || (await this.chain.holds(channelId, kept, roster))) return kept;
    if (mls.groupGeneration(kept) !== roster.generation) await this.states.retire(channelId, kept);
    return undefined;
  }

  /** The kept state, with a commit that went unanswered settled: the
   * server took it when its list holds it, else it did not. */
  private async settled(channelId: string): Promise<ClientState | undefined> {
    const p = await getJson<Pending>(this.store, `pending:${channelId}`);
    if (!p) return this.states.state(channelId);
    const [first] = await this.server.commits(channelId, p.epoch);
    const taken = first?.epoch === p.epoch && toBase64(first.commit) === p.commit;
    const state = mls.decodeState(fromBase64(taken ? p.state : p.rejected));
    await this.states.save(channelId, state);
    if (taken) await this.changes.record(channelId, p.changes);
    await this.store.delete(`pending:${channelId}`);
    return state;
  }

  private async joinByWelcome(
    trust: ChannelTrust,
    channelId: string,
    roster: Roster,
  ): Promise<ClientState | undefined> {
    // A further device of someone in the group takes the people only from
    // their other devices (the key backup): the tree it is added to may
    // hold a ghost. Without them it waits, the welcome kept for later.
    // Either the roster or the group's own tree may say so; the server
    // can hide a device from the roster, not from the tree.
    const known = await this.changes.known(channelId);
    const further = (userIds: { userId: string; id: string }[]) =>
      known.size === 0 &&
      userIds.some((d) => d.userId === this.device.userId && d.id !== this.device.deviceId);
    const listed = roster.members.flatMap((m) =>
      m.devices.filter((d) => d.inGroup).map((d) => ({ userId: m.userId, id: d.id })),
    );
    if (further(listed)) return undefined;
    const joinedBy = await welcomed(this.server, this.packages, this.device.deviceId, {
      ctx: trust.now,
      channelId,
      generation: roster.generation,
      wait: (joined) =>
        further(mls.leaves(joined).map((l) => ({ userId: l.userId, id: l.deviceId }))),
    });
    if (!joinedBy) return undefined;
    const { state } = joinedBy;
    await this.joined(channelId, state, peopleOf(joinedBy, known, trust.current));
    const caught = await this.chain.catchUp(channelId, state, roster.epoch, trust.current);
    // Skipped: the next sync reads the server's group again from here.
    if ('skipped' in caught) return state;
    if ('unapplied' in caught) await this.states.save(channelId, undefined);
    return 'state' in caught ? caught.state : undefined;
  }

  /** Joins by itself, only as a further device of a person in the group
   * (one of theirs sits in it) whose devices kept the channel's people:
   * the tree it joins may hold a device the server slipped in. A new
   * person, or one whose people are not in the key backup, waits for a
   * member's add. Only a GroupInfo of the server's epoch is joined: one of
   * another (a commit's poster may post a stale one) would make a commit
   * nobody applies. 'raced' when another commit came first. */
  private async joinExternally(
    ctx: MlsContext,
    channelId: string,
    roster: Roster,
  ): Promise<'joined' | 'raced' | 'no'> {
    const mine = roster.members.find((m) => m.userId === this.device.userId);
    if (!mine?.devices.some((d) => d.inGroup)) return 'no';
    const known = await this.changes.known(channelId);
    if (known.size === 0) return 'no';
    const group = mls.groupInfoGroup(roster.groupInfo);
    if (group?.channelId !== channelId || group.generation !== roster.generation)
      throw new Error(`the server handed another group as the group of ${channelId}`);
    if (mls.groupInfoEpoch(roster.groupInfo) !== BigInt(roster.epoch)) return 'no';
    const made = await mls.joinExternally(ctx, this.device, roster.groupInfo);
    await this.states.refuseReturning(made.state);
    try {
      await this.server.postCommit(channelId, {
        deviceId: this.device.deviceId,
        epoch: roster.epoch,
        commit: made.commit,
        groupInfo: made.groupInfo,
        added: [this.device.deviceId],
        removed: [],
        external: true,
      });
    } catch (e) {
      if (e instanceof Conflict) return 'raced';
      throw e;
    }
    await this.joined(channelId, made.state, known);
    return 'joined';
  }

  /** Adds a person to the channel's group, on the reader's explicit
   * action: every device of theirs this client trusts. The person counts
   * as in from now on, so a commit that fails is made again by the next. */
  async invite(channelId: string, synced: Synced, userId: string) {
    if (!synced.roster.members.some((m) => m.userId === userId))
      throw new Error(`${userId} is not a member of ${channelId}`);
    const people = new Set([...synced.people, userId]);
    await this.changes.setPeople(channelId, people);
    return this.admit(channelId, { ...synced, people });
  }

  /** Adds the trusted devices of the people in the group that are not in
   * it, and removes every leaf not trusted now (revoked devices, people
   * gone or with a changed key, strangers), in one commit; undefined when
   * the group moved on before it. It commits nothing that would leave an
   * untrusted leaf. */
  async admit(channelId: string, synced: Synced): Promise<ClientState | undefined> {
    const { current } = synced.trust;
    const leaves = mls.leaves(synced.state);
    const inTree = new Set(leaves.map((l) => l.deviceId));
    // A device the server still seats (one another member removed) joins
    // again by itself; adding it would be refused.
    const seated = new Set(
      synced.roster.members.flatMap((m) => m.devices.filter((d) => d.inGroup).map((d) => d.id)),
    );
    const add = [...current]
      .filter(([id, d]) => !inTree.has(id) && !seated.has(id) && synced.people.has(d.userId))
      .map(([id]) => id);
    const remove = leaves.filter((l) => !trustedLeaf(current, synced.people, l));
    if (add.length === 0 && remove.length === 0) return synced.state;
    const taken = await this.claim(channelId, add, current, synced.people);
    const made = await mls.commit(
      synced.trust.now,
      synced.state,
      taken.map((c) => c.keyPackage),
      remove.map((l) => l.leaf),
    );
    const strangers = mls.leaves(made.state).filter((l) => !trustedLeaf(current, synced.people, l));
    if (strangers.length > 0) {
      await this.states.save(channelId, mls.settle(made, false));
      throw new Untrusted(
        channelId,
        strangers.map((l) => l.deviceId),
      );
    }
    const epoch = synced.roster.epoch;
    const by = this.device.userId;
    const newcomers = taken.filter((c) => !leaves.some((l) => l.userId === c.userId));
    const changes: Change[] = [
      ...newcomers.map((c) => ({ ...c, kind: 'added' as const })),
      ...remove.map((l) => ({ ...l, kind: 'removed' as const })),
    ].map((c) => ({
      epoch,
      by,
      kind: c.kind,
      userId: c.userId,
      deviceId: c.deviceId,
      allowed: true,
    }));
    const ok = await this.post(channelId, epoch, made, {
      added: taken.map((c) => c.deviceId),
      removed: remove.map((l) => l.deviceId),
      changes,
    });
    return ok ? mls.settle(made, true) : undefined;
  }

  /** KeyPackages of the devices to add. The server says whose KeyPackage
   * it hands out; the KeyPackage says it for sure, and only one of a
   * device asked for, trusted now, with its certified key, is taken. */
  private async claim(channelId: string, add: string[], current: Known, people: Set<string>) {
    const claimed = add.length > 0 ? await this.server.claimKeyPackages(channelId, add) : [];
    return claimed.flatMap((c) => {
      const owner = mls.keyPackageOwner(c.keyPackage);
      return owner !== undefined &&
        owner.deviceId === c.deviceId &&
        add.includes(c.deviceId) &&
        trustedLeaf(current, people, owner)
        ? [{ ...c, userId: owner.userId }]
        : [];
    });
  }

  /** Posts a commit; false when the group moved on before it. Until the
   * server answers, the commit is pending: its secrets stay, and a later
   * sync settles it by the server's list. */
  private async post(
    channelId: string,
    epoch: number,
    made: mls.Pending,
    { changes, ...devices }: { added: string[]; removed: string[]; changes: Change[] },
  ): Promise<boolean> {
    await putJson(this.store, `pending:${channelId}`, {
      epoch,
      commit: toBase64(made.commit),
      state: toBase64(mls.encodeState(made.state)),
      rejected: toBase64(mls.encodeState(made.rejected)),
      changes,
    } satisfies Pending);
    try {
      await this.server.postCommit(channelId, {
        deviceId: this.device.deviceId,
        epoch,
        commit: made.commit,
        groupInfo: made.groupInfo,
        ...(made.welcome ? { welcome: made.welcome } : {}),
        ...devices,
        external: false,
      });
    } catch (e) {
      // A 5xx or a lost answer leaves the commit pending: the server may
      // have stored it.
      if (!(e instanceof Conflict || e instanceof Refused)) throw e;
      await this.states.save(channelId, mls.settle(made, false));
      await this.store.delete(`pending:${channelId}`);
      if (e instanceof Refused && devices.removed.length > 0)
        throw new Untrusted(channelId, devices.removed);
      if (e instanceof Refused) throw e;
      return false;
    }
    await this.states.save(channelId, made.state);
    await this.changes.record(channelId, changes);
    await this.store.delete(`pending:${channelId}`);
    return true;
  }
}
