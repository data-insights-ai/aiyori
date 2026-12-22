// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed poll's open ballots on the device (docs/explanation/documents-and-polls.md, "Polls, sealed"):
// a ballot names the poll and the choice, sealed under its epoch's ballot
// secret and signed by the voting device's leaf (ballotSeal.ts), which
// every member's device opens and tallies. The server checks only the
// epoch a ballot claims, so what a device opens is kept with the sender
// the group names, and admit.ts holds each ballot, kept or opened now, to
// every check of the ADR in one function. Opened ballots go to the
// key backup, as messages do: a person's restored device knows them.
import { fromBase64 } from '../bytes';
import { type Membership, type Synced, ballotSecretAt, sweepBallotSecrets } from '../groups';
import * as mls from '../mls';
import type { Sender } from '../payload';
import { Conflict, type Server } from '../server';
import { type Store, getJson, putJson } from '../store';
import { type Admitted, type Found, admit } from './admit';
import { type Envelope, digestOf, envelopeOf, seal, unseal } from './seal';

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

/** A sealed poll as listed: its message's id and ciphertext (base64),
 * whose epoch bounds its ballots, and its options' count and mode. */
export interface ListedPoll {
  id: string;
  ciphertext: string;
  options: number;
  multiple: boolean;
}

/** A ballot as listed: the voter the server lists it under, and its
 * ciphertext (base64). */
export interface ListedBallot {
  userId: string;
  ciphertext: string;
}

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

  /**
   * What this device counts of a sealed poll's listed ballots, in their
   * order: each goes through admit, opened just now or kept, so the two
   * cannot drift. A failed sync throws: the page says so and offers to
   * try again.
   */
  async open(channelId: string, poll: ListedPoll, rows: ListedBallot[]): Promise<Admitted[]> {
    const synced = await this.p.groups.sync(channelId);
    if (synced) {
      const at = { g: mls.groupGeneration(synced.state), e: Number(mls.epoch(synced.state)) };
      await sweepBallotSecrets(this.p.store, channelId, at);
    }
    const at = placeOf(fromBase64(poll.ciphertext));
    const place = at && { ...at, id: poll.id, options: poll.options, multiple: poll.multiple };
    const out: Admitted[] = [];
    for (const row of rows) {
      const bytes = fromBase64(row.ciphertext);
      const env = envelopeOf(bytes);
      const found = env ? await this.found(channelId, synced, env, bytes) : 'notBallot';
      const trustNow = synced?.trust.current;
      out.push(admit({ rowUserId: row.userId, env, poll: place, trustNow, found }));
    }
    return out;
  }

  /** The ballot of listed bytes with its sender, as this device kept it
   * or opens it now (keeping it); without a sync it opens none. */
  private async found(
    channelId: string,
    synced: Synced | undefined,
    env: Envelope,
    bytes: Uint8Array,
  ): Promise<Found> {
    const digest = await digestOf(bytes);
    const kept = await getJson<KeptBallot>(this.p.store, keyOf(channelId, digest));
    if (kept) return { sender: kept.sender, ballot: kept.ballot };
    if (!synced) return 'unopened';
    const found = await this.fresh(channelId, synced, env);
    if (typeof found === 'object') await this.keep({ channelId, digest, ...found });
    return found;
  }

  /** Opens a ballot with its epoch's secret and its leaf's key, as this
   * device kept them for that epoch (GroupStates.record). */
  private async fresh(
    channelId: string,
    { trust, state }: Synced,
    env: Envelope,
  ): Promise<{ sender: Sender; ballot: Ballot } | 'notBallot' | 'unopened'> {
    const secret = await ballotSecretAt(this.p.store, channelId, env);
    const at = `${mls.groupIdOf(channelId, env.g)}:${String(env.e)}`;
    const owner = (await getJson<Owner[]>(this.p.store, `leaves:${at}`))?.find(
      (o) => o.leaf === env.l,
    );
    if (!secret || !owner?.signatureKey) return 'unopened';
    const plain = await unseal(channelId, env, {
      secret: fromBase64(secret),
      signatureKey: fromBase64(owner.signatureKey),
    });
    const ballot = plain && decodeBallot(plain);
    if (!ballot) return 'notBallot';
    const people = await getJson<string[]>(this.p.store, `peopleAt:${at}`);
    // Trusted then, and in the group by a member's add then; an earlier
    // generation's sender only while trusted now.
    const current = env.g === mls.groupGeneration(state);
    const valid = current
      ? trust.validAt(owner.deviceId, owner.userId, env.e)
      : trust.current.get(owner.deviceId)?.userId === owner.userId;
    const verified = valid && (people?.includes(owner.userId) ?? false);
    return { sender: { userId: owner.userId, deviceId: owner.deviceId, verified }, ballot };
  }
}

/** The generation and epoch a message was sealed in. */
function placeOf(ciphertext: Uint8Array) {
  const group = mls.messageGroup(ciphertext);
  const epoch = mls.epochOf(ciphertext);
  return group && epoch !== undefined ? { g: group.generation, e: Number(epoch) } : undefined;
}
