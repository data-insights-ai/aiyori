// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The states a device keeps of a channel's groups (membership.ts): the
// current one, with who sat at each leaf and who was in the group in each
// epoch, which a message's sender is checked against, the devices that
// left its tree, and the last state of each earlier generation, to open
// its messages.
import type { ClientState } from 'ts-mls';

import type { Chain } from './chain';
import type { Changes } from './changes';
import { Stuck } from './groupErrors';
import { toBase64 } from '../bytes';
import * as mls from '../mls';
import { type Store, getJson, putJson } from '../store';

export class GroupStates {
  constructor(
    private readonly store: Store,
    private readonly changes: Changes,
  ) {}

  async state(channelId: string): Promise<ClientState | undefined> {
    const b = await this.store.get(`group:${channelId}`);
    const state = b && mls.decodeState(b);
    return state && mls.groupChannel(state) === channelId ? state : undefined;
  }

  /** Keeps the channel's current state; none ends it. A state this device
   * was removed by, an MLS commit it applied itself, ends it too, and the
   * devices it saw leave that group are forgotten: it comes back as a new
   * member, whom trust protects. Nothing the server says forgets them. */
  async save(channelId: string, state: ClientState | undefined) {
    if (state && !mls.removed(state)) {
      await this.store.put(`group:${channelId}`, mls.encodeState(state));
      await this.record(channelId, state);
      return;
    }
    await this.store.delete(`group:${channelId}`);
    if (state) await this.forget(mls.groupIdOf(channelId, mls.groupGeneration(state)));
  }

  private async forget(group: string) {
    await this.store.delete(`left:${group}`);
  }

  /** The kept last state of the earlier generation a message was sent
   * in, brought up to its epoch by the commits the server still keeps of
   * that generation (Chain.follow). */
  async archivedAt(message: Uint8Array, chain: Pick<Chain, 'follow'>) {
    const group = mls.messageGroup(message);
    const state = group && (await this.archived(group.channelId, group.generation));
    if (!group || !state) return undefined;
    const { channelId } = group;
    const to = Number(mls.epochOf(message));
    return chain.follow({ channelId, state, to, record: (s) => this.record(channelId, s) });
  }

  /** Keeps what a state says of its epoch, for its messages' senders. */
  async record(channelId: string, state: ClientState) {
    // Epochs count anew in each generation of the channel's group.
    const group = mls.groupIdOf(channelId, mls.groupGeneration(state));
    // Who sat at each leaf in each epoch: a message names its sender by
    // leaf, in the epoch it was sent in, which a later commit may reuse.
    // With its signature key, which a sealed ballot is checked by.
    const owners = mls.leaves(state).map((l) => ({
      leaf: l.leaf,
      userId: l.userId,
      deviceId: l.deviceId,
      signatureKey: toBase64(l.signatureKey),
    }));
    const epoch = String(mls.epoch(state));
    await putJson(this.store, `leaves:${group}:${epoch}`, owners);
    // The epoch's secret for ballots, kept while the device keeps the
    // channel: a ballot is opened whenever its poll is shown (ADR 0038,
    // "Polls, sealed").
    if (!(await this.store.get(`ballotKey:${group}:${epoch}`)))
      await putJson(
        this.store,
        `ballotKey:${group}:${epoch}`,
        toBase64(await mls.ballotSecret(state)),
      );
    await this.track(
      group,
      owners.map((o) => o.deviceId),
      Number(mls.epoch(state)),
    );
    // And who was in the group then: a sender who was not is unverified.
    await putJson(this.store, `peopleAt:${group}:${String(mls.epoch(state))}`, [
      ...(await this.changes.people(channelId)),
    ]);
    // The furthest epoch this device processed, which outlasts the state.
    const reached = Math.max(await this.reached(group), Number(mls.epoch(state)));
    await putJson(this.store, `reached:${group}`, reached);
  }

  /** Notes the devices that left the group's tree since the last save,
   * and those back in it by a commit this device applied. */
  private async track(group: string, now: string[], epoch: number) {
    const before = (await getJson<string[]>(this.store, `devices:${group}`)) ?? [];
    const left = await this.left(group);
    for (const id of before) if (!now.includes(id)) left.set(id, epoch);
    // Back in a tree this device applied a commit to: added again.
    for (const id of now) left.delete(id);
    await putJson(this.store, `devices:${group}`, now);
    await putJson(this.store, `left:${group}`, Object.fromEntries(left));
  }

  /** The devices that left the group's tree, by the epoch this device
   * first saw it without them. */
  private async left(group: string): Promise<Map<string, number>> {
    return leftOf(await getJson<unknown>(this.store, `left:${group}`));
  }

  /** Refuses (Stuck) a group to join whose tree holds a device that left
   * it as this device followed it, while this device stays in the group:
   * the server can hand an old GroupInfo or welcome, or a fork from before
   * the removal, never undo a removal this device saw. Only a commit this
   * device applies takes the device back in (track). */
  async refuseReturning(state: ClientState) {
    const channelId = mls.groupChannel(state);
    const group = mls.groupIdOf(channelId, mls.groupGeneration(state));
    const left = await this.left(group);
    // Whatever its epoch: a server can fork the group from before the
    // removal and number the fork's epochs past it.
    if (mls.leaves(state).some((l) => left.has(l.deviceId)))
      throw new Stuck(channelId, Number(mls.epoch(state)));
  }

  async reached(group: string): Promise<number> {
    return (await getJson<number>(this.store, `reached:${group}`)) ?? 0;
  }

  /** The last state of an earlier generation of the channel's group,
   * kept to open its messages; save puts it back as it moves on. */
  async archived(channelId: string, generation: number) {
    const b = await this.store.get(`archive:${mls.groupIdOf(channelId, generation)}`);
    return b && mls.decodeState(b);
  }

  async archive(channelId: string, state: ClientState) {
    const group = mls.groupIdOf(channelId, mls.groupGeneration(state));
    await this.store.put(`archive:${group}`, mls.encodeState(state));
  }

  /** Archives a state whose generation the channel left, and ends it as
   * the current one only while it is of that generation: a newer one,
   * stored meanwhile by another tab, stays. */
  async retire(channelId: string, state: ClientState) {
    await this.archive(channelId, state);
    const current = await this.state(channelId);
    if (current && mls.groupGeneration(current) === mls.groupGeneration(state))
      await this.store.delete(`group:${channelId}`);
  }
}

/** The stored devices that left a group, by epoch. A list (an older
 * format) counts every device as left for good, so it fails closed; any
 * other value but a plain object is none. A Map keeps keys such as
 * __proto__ away from any prototype. */
export function leftOf(stored: unknown): Map<string, number> {
  const out = new Map<string, number>();
  if (Array.isArray(stored)) {
    for (const id of stored) if (typeof id === 'string') out.set(id, Number.MAX_SAFE_INTEGER);
    return out;
  }
  if (typeof stored !== 'object' || stored === null) return out;
  const proto: unknown = Object.getPrototypeOf(stored);
  if (proto !== Object.prototype && proto !== null) return out;
  for (const [id, epoch] of Object.entries(stored))
    out.set(id, typeof epoch === 'number' ? epoch : Number.MAX_SAFE_INTEGER);
  return out;
}
