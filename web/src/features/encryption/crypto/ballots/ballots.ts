// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed poll's open ballots on the device (ADR 0038, "Polls, sealed"):
// a ballot names the poll and the choice, sealed under its epoch's ballot
// secret and signed by the voting device's leaf (ballotSeal.ts), which
// every member's device opens and tallies. The server checks only the
// epoch a ballot claims, so what a device opens is kept with the sender
// the group names, and the tally (polls/tally.ts in the page) holds each
// ballot to the voter the server lists it under. Opened ballots go to the
// key backup, as messages do: a person's restored device knows them.
import { fromBase64 } from '../bytes';
import type { Membership, Synced } from '../groups';
import * as mls from '../mls';
import type { Sender } from '../payload';
import { Conflict, type Server } from '../server';
import { type Store, getJson, putJson } from '../store';
import { digestOf, envelopeOf, seal, unseal } from './seal';

/** A ballot's plaintext: the poll's id (its message's), the values of
 * the options chosen, and when the voter's device sealed it. kind sets it
 * apart from a message's (payload.ts). */
export interface Ballot {
  v: 1;
  kind: 'ballot';
  pollId: string;
  choice: string[];
  at: number;
}

/** A listed ballot as the device opened it, with its sender from the
 * group; notBallot for bytes that are no ballot sealed by the leaf they
 * name; unopened for one sealed in an epoch this device was not in. */
export type OpenedBallot =
  | { state: 'open'; sender: Sender; ballot: Ballot }
  | { state: 'notBallot' }
  | { state: 'unopened' };

/** An opened ballot the device keeps and hands to the key backup, by the
 * digest of the bytes the server lists. */
export interface KeptBallot {
  channelId: string;
  digest: string;
  sender: Sender;
  ballot: Ballot;
}

const encode = (b: Ballot) => new TextEncoder().encode(JSON.stringify(b));

/** The ballot of opened bytes; undefined for bytes that are none. */
export function decodeBallot(bytes: Uint8Array): Ballot | undefined {
  try {
    const b = JSON.parse(new TextDecoder().decode(bytes)) as Partial<Ballot>;
    const ok =
      b.v === 1 &&
      b.kind === 'ballot' &&
      typeof b.pollId === 'string' &&
      Array.isArray(b.choice) &&
      b.choice.every((c) => typeof c === 'string') &&
      Number.isSafeInteger(b.at);
    return ok ? (b as Ballot) : undefined;
  } catch {
    return undefined;
  }
}

const keyOf = (channelId: string, digest: string) => `ballot:${channelId}:${digest}`;

const unopened: OpenedBallot = { state: 'unopened' };
const notBallot: OpenedBallot = { state: 'notBallot' };

type Owner = { leaf: number; userId: string; deviceId: string; signatureKey?: string };

export class Ballots {
  constructor(
    private readonly p: {
      server: Server;
      store: Store;
      groups: Membership;
      device: mls.DeviceKeys;
      synced: (channelId: string) => Promise<Synced>;
      backup: (kept: KeptBallot) => Promise<void>;
    },
  ) {}

  private async keep(k: KeptBallot) {
    await putJson(this.p.store, keyOf(k.channelId, k.digest), k);
    await this.p.backup(k);
  }

  /** Takes ballots from the key backup; one kept already stays. */
  async restore(entries: KeptBallot[]) {
    for (const e of entries) {
      const key = keyOf(e.channelId, e.digest);
      if (!(await this.p.store.get(key))) await putJson(this.p.store, key, e);
    }
  }

  /** Seals and casts this person's ballot; replace where they voted on a
   * changeable poll. Each sealing is kept before it is sent, so a lost
   * answer still leaves the device its own ballot. A Conflict the group's
   * epoch does not explain (the poll closed, a ballot is there) is the
   * caller's. */
  async cast(channelId: string, pollId: string, choice: string[], replace: boolean) {
    const ballot: Ballot = { v: 1, kind: 'ballot', pollId, choice, at: Date.now() };
    const { device, server } = this.p;
    const me = { userId: device.userId, deviceId: device.deviceId, verified: true };
    let synced = await this.p.synced(channelId);
    for (let attempt = 0; attempt < 4; attempt++) {
      const leaf = mls.leaves(synced.state).find((l) => l.deviceId === device.deviceId)?.leaf;
      if (leaf === undefined) break;
      const sealed = await seal(
        channelId,
        synced.state,
        { leaf, signKey: device.signKey },
        encode(ballot),
      );
      await this.keep({ channelId, digest: await digestOf(sealed.bytes), sender: me, ballot });
      try {
        await server.castBallot(pollId, { ciphertext: sealed.bytes, epoch: sealed.epoch, replace });
        return;
      } catch (e) {
        if (!(e instanceof Conflict)) throw e;
        synced = await this.p.synced(channelId);
        if (Number(mls.epoch(synced.state)) === sealed.epoch) throw e;
      }
    }
    throw new Conflict('the group kept moving on');
  }

  /** Opens a poll's listed ballots (base64), in their order. A failed
   * sync throws: the page says so and offers to try again. */
  async open(channelId: string, ciphertexts: string[]): Promise<OpenedBallot[]> {
    const synced = await this.p.groups.sync(channelId);
    const out: OpenedBallot[] = [];
    for (const text of ciphertexts) {
      const bytes = fromBase64(text);
      const digest = await digestOf(bytes);
      const kept = await getJson<KeptBallot>(this.p.store, keyOf(channelId, digest));
      if (kept) {
        out.push({ state: 'open', sender: kept.sender, ballot: kept.ballot });
        continue;
      }
      const opened = synced ? await this.fresh(channelId, synced, bytes) : unopened;
      if (opened.state === 'open')
        await this.keep({ channelId, digest, sender: opened.sender, ballot: opened.ballot });
      out.push(opened);
    }
    return out;
  }

  /** Opens a ballot with its epoch's secret and its leaf's key, as this
   * device kept them for that epoch (GroupStates.record). */
  private async fresh(
    channelId: string,
    { trust, state }: Synced,
    bytes: Uint8Array,
  ): Promise<OpenedBallot> {
    const env = envelopeOf(bytes);
    if (!env) return notBallot;
    const group = mls.groupIdOf(channelId, env.g);
    const at = `${group}:${String(env.e)}`;
    const secret = await getJson<string>(this.p.store, `ballotKey:${at}`);
    const owner = (await getJson<Owner[]>(this.p.store, `leaves:${at}`))?.find(
      (o) => o.leaf === env.l,
    );
    if (!secret || !owner?.signatureKey) return unopened;
    const plain = await unseal(channelId, env, {
      secret: fromBase64(secret),
      signatureKey: fromBase64(owner.signatureKey),
    });
    const ballot = plain && decodeBallot(plain);
    if (!ballot) return notBallot;
    const people = await getJson<string[]>(this.p.store, `peopleAt:${at}`);
    // Trusted then, and in the group by a member's add then; an earlier
    // generation's sender only while trusted now.
    const current = env.g === mls.groupGeneration(state);
    const valid = current
      ? trust.validAt(owner.deviceId, owner.userId, env.e)
      : trust.current.get(owner.deviceId)?.userId === owner.userId;
    const verified = valid && (people?.includes(owner.userId) ?? false);
    return {
      state: 'open',
      sender: { userId: owner.userId, deviceId: owner.deviceId, verified },
      ballot,
    };
  }
}
