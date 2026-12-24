// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Following a channel's group from commit to commit (docs/adr/0006). Every
// member's browser applies a commit by the same rules: MLS's own checks,
// an authentication service that needs a leaf to name a device and nothing
// else (memberAuthentication), and the GroupInfo its committer posted,
// which must state the group the commit leads to. Nothing only one device
// holds decides, so a commit one member cannot apply, none can. The member
// reports it; the server skips it (it and every later commit go, and the
// next commit made from that epoch is taken) only once enough members
// report it, never on one member's word. Until then the member leaves its
// state and joins again by itself, from the GroupInfo the server holds:
// that also covers the one part of a commit that is each member's own, the
// path secret encrypted to it, which a committer may garble for one member
// only. A device whose state the server's chain no longer holds (a commit
// it applied was skipped) joins again the same way (holds).
import type { ClientState } from 'ts-mls';

import type { Changes } from './changes';
import { Stuck } from './groupErrors';
import { type ChannelTrust, memberAuthentication } from '../trust';
import * as mls from '../mls';
import { Conflict, Refused, type Roster, type Server, type ServerCommit } from '../server';

/** Where catching up ended: at a state (undefined once this device was
 * removed); at a commit the server skipped, after which its group is at
 * another epoch than the roster said; or at a commit this device cannot
 * apply and the server still holds, which it leaves to join again. */
export type Caught = { state: ClientState | undefined } | { skipped: true } | { unapplied: true };

export class Chain {
  private readonly ctx = mls.contextOf(memberAuthentication());

  constructor(
    private readonly server: Server,
    private readonly changes: Changes,
    private readonly deviceId: string,
    private readonly save: (channelId: string, state: ClientState | undefined) => Promise<void>,
  ) {}

  /** Whether a kept state is on the server's chain: of its generation, and
   * the server's record of the state's epoch states the same group. */
  async holds(channelId: string, state: ClientState, roster: Roster): Promise<boolean> {
    if (mls.groupGeneration(state) !== roster.generation) return false;
    const at = Number(mls.epoch(state));
    if (at > roster.epoch) return false;
    if (at === roster.epoch) return mls.sameContext(roster.groupInfo, state);
    if (at === 0) return true;
    const before = (await this.server.commits(channelId, at - 1)).find((c) => c.epoch === at - 1);
    return before !== undefined && mls.sameContext(before.groupInfo, state);
  }

  /** Applies the commits from the state's epoch up to `to`, skipping the
   * first that does not apply. */
  async catchUp(
    channelId: string,
    from: ClientState,
    to: number,
    trust: ChannelTrust,
  ): Promise<Caught> {
    let state = from;
    while (Number(mls.epoch(state)) < to) {
      const at = Number(mls.epoch(state));
      const next = (await this.server.commits(channelId, at)).find((c) => c.epoch === at);
      if (!next) throw new Stuck(channelId, at);
      const applied = await this.apply(channelId, state, next, trust);
      if (!applied)
        return (await this.report(channelId, at)) ? { skipped: true } : { unapplied: true };
      if (mls.removed(applied)) {
        await this.save(channelId, applied);
        return { state: undefined };
      }
      state = applied;
      await this.save(channelId, state);
    }
    return { state };
  }

  /** The state a commit leads to; undefined for one that does not apply:
   * not a commit of the epoch it is listed under, refused by MLS, or with
   * a GroupInfo of another group. */
  private async apply(
    channelId: string,
    state: ClientState,
    c: ServerCommit,
    trust: ChannelTrust,
  ): Promise<ClientState | undefined> {
    if (mls.commitEpoch(c.commit) !== mls.epoch(state)) return undefined;
    try {
      return await this.changes.process(channelId, {
        ctx: await this.ctx,
        trust,
        state,
        commit: c.commit,
        stated: c.groupInfo,
      });
    } catch {
      return undefined;
    }
  }

  /** Brings a state of the generation a reset left up to epoch to with
   * that generation's commits the server still keeps, to open its
   * messages; record keeps each epoch's leaves. It reports nothing and
   * logs nothing: it stops at the first commit that does not apply, or
   * when the server keeps none. */
  async follow(f: {
    channelId: string;
    state: ClientState;
    to: number;
    record: (state: ClientState) => Promise<void>;
  }): Promise<ClientState> {
    let state = f.state;
    const generation = mls.groupGeneration(state);
    while (Number(mls.epoch(state)) < f.to) {
      const at = Number(mls.epoch(state));
      const next = await this.server
        .commits(f.channelId, at, generation)
        .then((cs) => cs.find((c) => c.epoch === at))
        .catch(() => undefined);
      const after = next && (await this.applied(state, next));
      if (!after) break;
      state = after;
      await f.record(state);
    }
    return state;
  }

  /** The state a commit of a left generation leads to, checked as any
   * commit is, without recording its changes. */
  private async applied(state: ClientState, c: ServerCommit) {
    if (mls.commitEpoch(c.commit) !== mls.epoch(state)) return undefined;
    try {
      const r = await mls.processCommit(await this.ctx, state, c.commit);
      return mls.removed(r.state) || !mls.sameContext(c.groupInfo, r.state) ? undefined : r.state;
    } catch {
      return undefined;
    }
  }

  /** Reports the commit made from an epoch; whether the server's group is
   * back at that epoch (this report made the quorum, or others' did). The
   * server refuses to skip one that removes devices, and one reporter's
   * repeats. */
  private async report(channelId: string, epoch: number): Promise<boolean> {
    try {
      return (await this.server.skipCommit(channelId, epoch, this.deviceId)) === epoch;
    } catch (e) {
      if (e instanceof Conflict) return true;
      if (e instanceof Refused) return false;
      throw e;
    }
  }
}
