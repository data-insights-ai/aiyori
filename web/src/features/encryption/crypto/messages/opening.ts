// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Opening one application message of a channel's group (ADR 0006): with
// the state of the group generation it was sent in, its sender the leaf
// that encrypted it in its epoch, never whom the server names.
import type { ClientState } from 'ts-mls';

import { type Membership, senderAt } from '../groups';
import * as mls from '../mls';
import type { Listed, Opened, Payload, Sender } from '../payload';
import type { Store } from '../store';
import type { ChannelTrust } from '../trust';

/** What a decoder made of the opened bytes, with its sender; state is
 * the group's state after it when the message was of the current
 * generation, to open the next one of a batch with. */
export interface Fresh<T> {
  value: T;
  sender: Sender;
  state: ClientState | undefined;
}

/** The channel a ciphertext is opened in, what this device trusts there,
 * and its group's current state, if it holds one. */
export interface Where {
  channelId: string;
  trust: ChannelTrust;
  state: ClientState | undefined;
}

export class Opening {
  constructor(
    private readonly store: Store,
    private readonly groups: Membership,
  ) {}

  /**
   * Opens a ciphertext with the state of the group it was sent in: the
   * current one, or that of an earlier generation (archivedAt). decode
   * answers undefined for bytes that are not a message: nothing is saved
   * then, so the ratchet key stays for what the bytes are. The state
   * moves on and is kept only when decode takes the bytes. Undefined when
   * it cannot be opened, is of another channel, or decode refuses it.
   */
  async fresh<T>(
    { channelId, trust, state }: Where,
    ciphertext: Uint8Array,
    decode: (plain: Uint8Array) => NonNullable<T> | undefined,
  ): Promise<Fresh<T> | undefined> {
    const group = mls.messageGroup(ciphertext);
    if (group?.channelId !== channelId) return undefined;
    const current = state !== undefined && mls.groupGeneration(state) === group.generation;
    const { states, chain } = this.groups;
    const from = current ? state : await states.archivedAt(ciphertext, chain);
    if (!from) return undefined;
    const opened = await this.open({ channelId, trust, state }, from, ciphertext);
    const value = opened && decode(opened.plain);
    if (!opened || value === undefined) return undefined;
    opened.erase();
    if (current) await states.save(channelId, opened.state);
    else await states.archive(channelId, opened.state);
    return { value, sender: opened.sender, state: current ? opened.state : undefined };
  }

  /** The bytes and their sender: the leaf that encrypted them, in the
   * epoch it encrypted in. A leaf that is no member's wrote no message:
   * nothing opens, and its key stays, as a device this one has yet to hear
   * of is a member's once its certificate is here. */
  private async open(where: Where, from: ClientState, ciphertext: Uint8Array) {
    const { channelId, trust } = where;
    const at = { g: mls.groupGeneration(from), e: Number(mls.epochOf(ciphertext)) };
    try {
      const r = await mls.decrypt(trust.now, from, ciphertext);
      const place = { ...at, l: r.sender };
      const sent = await senderAt(this.store, channelId, { ...where, held: from }, place);
      if (!sent || sent === 'none') return undefined;
      return { ...r, sender: sent.sender };
    } catch {
      return undefined;
    }
  }
}

/** A message as this device keeps it. */
export type Stored = { payload: Payload; sender: Sender };

/** A message this device could not open: one sent before it joined, or
 * one it cannot read yet. */
export function unopened(m: Listed, joined: number): Opened {
  const sent = mls.epochOf(m.ciphertext);
  return sent !== undefined && Number(sent) < joined
    ? { state: 'beforeJoined' }
    : { state: 'notYet' };
}

/** An opened message, unverified when misplaced or listed before an
 * earlier one of its sender; last holds each sender's highest count. */
export function inOrder(
  o: Stored & { misplaced?: true | undefined },
  last: Map<string, number>,
): Opened {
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
