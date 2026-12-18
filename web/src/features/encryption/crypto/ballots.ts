// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed poll's open ballots on the device (ADR 0038, "Polls, sealed"):
// a ballot is an MLS application message of the channel's group naming
// the poll and the choice inside, which every member's device opens and
// tallies. The server checks only the epoch a ballot claims, so what a
// device opens is kept with the sender the group names, and the tally
// (polls/tally.ts in the page) holds each ballot to the voter the server
// lists it under. Ballots stay on the device: a later device of a member
// counts those it cannot open apart, as messages read "from when you
// joined".
import { toBase64, fromBase64 } from './bytes';
import type { Membership, Synced } from './groups';
import * as mls from './mls';
import type { Opening } from './opening';
import type { Sender } from './payload';
import { Conflict, type Server } from './server';
import { type Store, getJson, putJson } from './store';

/** A ballot's plaintext: the poll's id (its message's), the values of
 * the options chosen, and when the voter's device sealed it. */
export interface Ballot {
  v: 1;
  kind: 'ballot';
  pollId: string;
  choice: string[];
  at: number;
}

/** A listed ballot as the device opened it: its sender from the group,
 * and the ballot, undefined when the bytes are none. */
export type OpenedBallot =
  { state: 'open'; sender: Sender; ballot: Ballot | undefined } | { state: 'unopened' };

const encode = (b: Ballot) => new TextEncoder().encode(JSON.stringify(b));

/** The ballot of decrypted bytes; null for bytes that are none, which
 * still moved the ratchet on, so the device keeps them as such. */
export function decodeBallot(bytes: Uint8Array): Ballot | null {
  try {
    const b = JSON.parse(new TextDecoder().decode(bytes)) as Partial<Ballot>;
    const ok =
      b.v === 1 &&
      b.kind === 'ballot' &&
      typeof b.pollId === 'string' &&
      Array.isArray(b.choice) &&
      b.choice.every((c) => typeof c === 'string') &&
      Number.isSafeInteger(b.at);
    return ok ? (b as Ballot) : null;
  } catch {
    return null;
  }
}

type Kept = { sender: Sender; ballot: Ballot | null };

export class Ballots {
  constructor(
    private readonly p: {
      server: Server;
      store: Store;
      groups: Membership;
      opening: Opening;
      me: () => Sender;
      synced: (channelId: string) => Promise<Synced>;
    },
  ) {}

  /** Where an opened ballot is kept: by its ciphertext, which MLS opens
   * only once. */
  private async key(channelId: string, ciphertext: Uint8Array) {
    const digest = await crypto.subtle.digest('SHA-256', new Uint8Array(ciphertext));
    return `ballot:${channelId}:${toBase64(new Uint8Array(digest))}`;
  }

  /** Seals and casts this person's ballot; replace where they voted on a
   * changeable poll. A Conflict the group's epoch does not explain (the
   * poll closed, a ballot is there) is the caller's. */
  async cast(channelId: string, pollId: string, choice: string[], replace: boolean) {
    const ballot: Ballot = { v: 1, kind: 'ballot', pollId, choice, at: Date.now() };
    const { groups, server } = this.p;
    let synced = await this.p.synced(channelId);
    for (let attempt = 0; attempt < 4; attempt++) {
      const sealed = await mls.encrypt(synced.trust.now, synced.state, encode(ballot));
      // The ratchet moved on whether or not the server takes the ballot.
      await groups.states.save(channelId, sealed.state);
      const epoch = Number(mls.epoch(synced.state));
      try {
        await server.castBallot(pollId, { ciphertext: sealed.ciphertext, epoch, replace });
        // MLS gives no sender its own message back.
        await putJson(this.p.store, await this.key(channelId, sealed.ciphertext), {
          sender: this.p.me(),
          ballot,
        } satisfies Kept);
        return;
      } catch (e) {
        if (!(e instanceof Conflict)) throw e;
        synced = await this.p.synced(channelId);
        if (Number(mls.epoch(synced.state)) === epoch) throw e;
      }
    }
    throw new Conflict('the group kept moving on');
  }

  /** Opens a poll's listed ballots (base64), in their order. */
  async open(channelId: string, ciphertexts: string[]): Promise<OpenedBallot[]> {
    const synced = await this.p.groups.sync(channelId).catch(() => undefined);
    let state = synced?.state;
    const out: OpenedBallot[] = [];
    for (const text of ciphertexts) {
      const ciphertext = fromBase64(text);
      const key = await this.key(channelId, ciphertext);
      let kept = await getJson<Kept>(this.p.store, key);
      if (!kept && synced) {
        const where = { channelId, trust: synced.trust, state };
        const fresh = await this.p.opening.fresh(where, ciphertext, decodeBallot);
        if (fresh) {
          state = fresh.state ?? state;
          kept = { sender: fresh.sender, ballot: fresh.value };
          await putJson(this.p.store, key, kept);
        }
      }
      out.push(
        kept ? { state: 'open', sender: kept.sender, ballot: kept.ballot ?? undefined } : unopened,
      );
    }
    return out;
  }
}

const unopened: OpenedBallot = { state: 'unopened' };
