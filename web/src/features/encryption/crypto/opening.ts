// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Opening one application message of a channel's group (ADR 0006): with
// the state of the group generation it was sent in, its sender the leaf
// that encrypted it in its epoch, never whom the server names. Messages
// (client.ts) and a sealed poll's ballots (ballots.ts) both open this way.
import type { ClientState } from 'ts-mls';

import type { Membership } from './groups';
import * as mls from './mls';
import type { Sender } from './payload';
import { toBase64 } from './bytes';
import { type Store, getJson, putJson } from './store';
import type { ChannelTrust } from './trust';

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

/** A ciphertext's SHA-256 in base64: what a device keeps of it by. */
export async function digestOf(ciphertext: Uint8Array): Promise<string> {
  return toBase64(
    new Uint8Array(await crypto.subtle.digest('SHA-256', new Uint8Array(ciphertext))),
  );
}

const messageKey = async (channelId: string, ciphertext: Uint8Array) =>
  `listed:${channelId}:${await digestOf(ciphertext)}`;

export class Opening {
  constructor(
    private readonly store: Store,
    private readonly groups: Membership,
  ) {}

  /** Notes a ciphertext this device opened and decoded as a message, so
   * a ballot of the same bytes counts as none (ballots.ts). Only by what
   * the bytes decode to, never by where the server listed them: a member
   * who posts another's ballot as a message would otherwise have it
   * dropped. */
  async markMessage(channelId: string, ciphertext: Uint8Array) {
    const key = await messageKey(channelId, ciphertext);
    if (!(await this.store.get(key))) await putJson(this.store, key, true);
  }

  /** Whether this device decoded the ciphertext as a message. */
  async isMessage(channelId: string, ciphertext: Uint8Array): Promise<boolean> {
    return (await this.store.get(await messageKey(channelId, ciphertext))) !== undefined;
  }

  /**
   * Opens a ciphertext with the state of the group it was sent in: the
   * current one, or that of an earlier generation (archivedAt). decode
   * answers undefined for bytes that are not what the caller opens (a
   * message's for a ballot, a ballot's for a message): nothing is saved
   * then, so the ratchet key stays for what the bytes are, and a member
   * who hands in one kind as the other makes no device lose it. The state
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
    const earlier = !current;
    const opened = await this.open(channelId, trust, { state: from, earlier }, ciphertext);
    const value = opened && decode(opened.plain);
    if (!opened || value === undefined) return undefined;
    if (current) await states.save(channelId, opened.state);
    else await states.archive(channelId, opened.state);
    return { value, sender: opened.sender, state: current ? opened.state : undefined };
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
      if (!leaf) return undefined;
      const people = await getJson<string[]>(this.store, `peopleAt:${group}:${String(epoch)}`);
      // Trusted then, and in the group by a member's add then.
      const valid = earlier
        ? trust.current.get(leaf.deviceId)?.userId === leaf.userId
        : trust.validAt(leaf.deviceId, leaf.userId, epoch);
      const verified = valid && (people?.includes(leaf.userId) ?? false);
      return {
        state: r.state,
        plain: r.plain,
        sender: { userId: leaf.userId, deviceId: leaf.deviceId, verified },
      };
    } catch {
      return undefined;
    }
  }
}
