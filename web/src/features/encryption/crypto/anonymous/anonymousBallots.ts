// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Voting and counting in an anonymous sealed poll on this device
// (docs/explanation/documents-and-polls.md, "Anonymous ballots"). The
// member's device asks for its one token as itself; the ballot goes later,
// on its own, with nothing that says whose it is. Once the poll closed
// every device lists the same box and counts it the same.
import { validChoice } from '../ballots';
import { fromBase64, toBase64 } from '../bytes';
import {
  type Membership,
  type Place,
  type Synced,
  keepPollSecret,
  memberAt,
  placeOf,
  pollSecret,
  secretAt,
} from '../groups';
import * as mls from '../mls';
import type { Payload } from '../payload';
import { Conflict, Refused, type Server } from '../server';
import { type Store, getJson, putJson } from '../store';
import { seal } from './box';
import { type Count, count } from './count';
import { sendAt } from './delay';
import { ask, keyOf, unblind } from './token';
import { type Vote, keepVote, voteOf, votes } from './vote';

/** This device cannot vote: it holds no secret or no sound key of the
 * poll, or another device of the person took the token. */
export class CannotVote extends Error {
  constructor(why: string) {
    super(why);
    this.name = 'CannotVote';
  }
}

/** The member's own vote as the page shows it. */
export interface MyVote {
  choice: string[];
  /** cannot: this device holds no secret of the poll. unfinished: it asked
   * for the token and cast nothing yet. waiting: the ballot goes to the
   * server by itself while Aiyori is open. late: the poll closed before it
   * went. */
  state: 'none' | 'cannot' | 'unfinished' | 'waiting' | 'sent' | 'late';
}

const resultKey = (channelId: string, pollId: string) => `anonymousResult:${channelId}:${pollId}`;

/** The bytes a member's device signs to ask for a token: what it asks for
 * and where its group is. */
export const requestText = (
  channelId: string,
  pollId: string,
  r: { generation: number; epoch: number; blinded: string },
) =>
  new TextEncoder().encode(
    `aiyori ballot token request\n${channelId}\n${pollId}\n${String(r.generation)}:${String(r.epoch)}\n${r.blinded}`,
  );

/** Whether the server judged the ballot: the poll closed or its box holds
 * another of this token (409), or it does not verify (422). Any other
 * answer is of the way there (a slow connection's 408, a limit's 429, a
 * proxy's 403, a release without the route) and must not cost the vote;
 * the poll's closing ends the attempts. */
const refusedForGood = (e: unknown) =>
  e instanceof Conflict || (e instanceof Refused && e.status === 422);

export class AnonymousBallots {
  /** Set once this engine looked at what was due before it started. */
  private started = false;

  constructor(
    private readonly p: {
      server: Server;
      store: Store;
      groups: Membership;
      device: mls.DeviceKeys;
      synced: (channelId: string) => Promise<Synced>;
      /** The poll's message as this device keeps it. */
      message: (channelId: string, id: string) => Promise<Payload | undefined>;
    },
  ) {}

  /** Keeps the secret an anonymous poll's ballots are sealed under, that
   * of the epoch its message was sealed in. */
  async keepSecret({ channelId, id, poll }: Payload, at: Place | undefined) {
    if (!poll?.anonymous || !at) return;
    const { store } = this.p;
    const secret = await secretAt(store, 'anonymous ballot', channelId, at);
    const { closesAt } = poll.anonymous;
    if (secret) await keepPollSecret(store, channelId, { id, closesAt }, { ...at, secret });
  }

  /** The poll as its author sealed it, the only word on its key, its modes
   * and its closing time: what the server says of them counts for nothing.
   * Undefined without its secret. */
  private async poll(channelId: string, pollId: string) {
    const content = (await this.p.message(channelId, pollId))?.poll;
    const kept = await pollSecret(this.p.store, channelId, pollId);
    if (!content?.anonymous || !kept) return undefined;
    const { publicKey: spki, votes: mode, closesAt } = content.anonymous;
    const publicKey = await keyOf(spki);
    if (!publicKey) return undefined;
    return {
      channelId,
      pollId,
      secret: fromBase64(kept.secret),
      publicKey,
      options: content.options.length,
      multiple: content.multiple,
      changeable: mode === 'changeable',
      closesAt: Date.parse(closesAt),
    };
  }

  /** Votes, or changes the vote: takes the token if there is none, seals
   * the choice and keeps the ballot for send. Conflict once the poll closed
   * or where a vote stands and may not change. */
  async vote(channelId: string, pollId: string, choice: string[]) {
    const poll = await this.poll(channelId, pollId);
    if (!poll) throw new CannotVote('no secret of this poll');
    if (Date.now() >= poll.closesAt) throw new Conflict('the poll closed');
    if (!validChoice(poll, choice)) throw new Error('no choice of this poll');
    const before = await voteOf(this.p.store, pollId);
    if (before?.ballot && !poll.changeable) throw new Conflict('the vote is final');
    const { vote, holder } = await this.holder(poll, before ?? (await this.fresh(poll)));
    // A revision goes up only once the server may have seen the last one:
    // a first ballot of a higher one would say its voter changed their mind.
    const last = vote.ballot?.revision ?? 0;
    const revision = vote.ballot && !vote.tried ? last : last + 1;
    const keys = { key: vote.key, signKey: fromBase64(vote.signKey), ...holder };
    await keepVote(this.p.store, pollId, {
      channelId,
      closesAt: vote.closesAt,
      key: vote.key,
      signKey: vote.signKey,
      holder,
      choice,
      ballot: await seal(poll, keys, revision, choice),
      due: sendAt(Date.now(), poll.closesAt),
    });
  }

  private async fresh(poll: { channelId: string; closesAt: number }): Promise<Vote> {
    const pair = await (await mls.ciphersuite()).signature.keygen();
    return {
      channelId: poll.channelId,
      closesAt: poll.closesAt,
      key: toBase64(pair.publicKey),
      signKey: toBase64(pair.signKey),
    };
  }

  /** The vote with its token. What was asked is kept before it goes out:
   * the server gives a member one token, and gives the same one again to
   * the same request, so a lost answer costs no vote. */
  private async holder(
    { channelId, pollId, publicKey }: { channelId: string; pollId: string; publicKey: CryptoKey },
    vote: Vote,
  ) {
    if (vote.holder) return { vote, holder: vote.holder };
    const asked = vote.asked ?? (await ask(publicKey, pollId, vote.key));
    await keepVote(this.p.store, pollId, { ...vote, asked });
    const blindSignature = await this.token(channelId, pollId, asked.blinded);
    const token = await unblind(publicKey, { pollId, key: vote.key }, asked, blindSignature).catch(
      () => {
        throw new CannotVote('the server signed with another key than the poll’s');
      },
    );
    const holder = { randomizer: asked.randomizer, token };
    const rest = { ...vote };
    delete rest.asked;
    await keepVote(this.p.store, pollId, { ...rest, holder });
    return { vote: rest, holder };
  }

  /** Asks for the token as this device, in the group's epoch now. */
  private async token(channelId: string, pollId: string, blinded: string): Promise<string> {
    const { device, server } = this.p;
    for (let attempt = 0; attempt < 4; attempt++) {
      const { g: generation, e: epoch } = placeOf((await this.p.synced(channelId)).state);
      const text = requestText(channelId, pollId, { generation, epoch, blinded });
      const signature = toBase64(await mls.signWith(device.signKey, text));
      const { deviceId } = device;
      try {
        const r = { deviceId, generation, epoch, blinded, signature };
        return await server.issueBallotToken(pollId, r);
      } catch (e) {
        if (!(e instanceof Conflict)) throw e;
        const now = placeOf((await this.p.synced(channelId)).state);
        // The poll closed, or the person's other device took the token.
        if (now.g === generation && now.e === epoch) throw e;
      }
    }
    throw new Conflict('the group kept moving on');
  }

  /** This device's vote. */
  async mine(channelId: string, pollId: string): Promise<MyVote> {
    const vote = await voteOf(this.p.store, pollId);
    if (!vote?.choice || !vote.ballot) {
      if (!(await this.poll(channelId, pollId))) return { choice: [], state: 'cannot' };
      return { choice: [], state: vote ? 'unfinished' : 'none' };
    }
    const state = vote.late ? 'late' : vote.due === undefined ? 'sent' : 'waiting';
    return { choice: vote.choice, state };
  }

  /** Sends the ballots whose time came, and answers when to look again;
   * undefined when none waits. What was due while Aiyori was closed waits
   * anew: sent as the person comes back it would be theirs for all to see. */
  async send(): Promise<number | undefined> {
    const now = Date.now();
    const waiting = [...(await votes(this.p.store, now))].filter(([, v]) => v.due !== undefined);
    const overdue = !this.started;
    this.started = true;
    let next: number | undefined;
    for (const [pollId, vote] of waiting) {
      let due = vote.due;
      if (due !== undefined && due <= now) {
        due = overdue && now < vote.closesAt ? sendAt(now, vote.closesAt) : undefined;
        if (due === undefined) due = await this.sendOne(pollId, vote);
        else await keepVote(this.p.store, pollId, { ...vote, due });
      }
      if (due !== undefined) next = Math.min(next ?? due, due);
    }
    return next;
  }

  /** Sends one ballot; it answers when to try again, unless the server
   * took it or refused the ballot itself. */
  private async sendOne(pollId: string, vote: Vote): Promise<number | undefined> {
    const rest = { ...vote };
    delete rest.due;
    if (!vote.ballot || Date.now() >= vote.closesAt) {
      await keepVote(this.p.store, pollId, { ...rest, late: true });
      return undefined;
    }
    await keepVote(this.p.store, pollId, { ...vote, tried: true });
    try {
      await this.p.server.castAnonymousBallot(pollId, vote.ballot);
    } catch (e) {
      if (refusedForGood(e)) {
        await keepVote(this.p.store, pollId, { ...rest, tried: true, late: true });
        return undefined;
      }
      const due = sendAt(Date.now(), vote.closesAt);
      await keepVote(this.p.store, pollId, { ...vote, tried: true, due });
      return due;
    }
    await keepVote(this.p.store, pollId, { ...rest, tried: true });
    return undefined;
  }

  /** Counts a closed poll's box. A count once made stays, whatever the
   * server lists later. */
  async count(channelId: string, pollId: string): Promise<Count> {
    const { server, store } = this.p;
    const kept = await getJson<Count>(store, resultKey(channelId, pollId));
    if (kept) return kept;
    const poll = await this.poll(channelId, pollId);
    if (!poll || Date.now() < poll.closesAt) return { state: 'closed' };
    const requests = await server.ballotTokens(pollId);
    const { items: ballots, tooFew } = await server.anonymousBallots(pollId);
    if (tooFew) return { state: 'few' };
    const asked = await this.asked(channelId, pollId, requests.items);
    const vote = await voteOf(store, pollId);
    const sent = vote?.due === undefined && !vote?.late;
    const mine = sent ? vote?.ballot : undefined;
    const result = await count(poll, { ballots, asked, erased: requests.erased }, mine);
    if (result.state === 'counted') await putJson(store, resultKey(channelId, pollId), result);
    return result;
  }

  /** How many members' devices asked for a token: each request signed by a
   * device that was the member's in the epoch it names, one per member. */
  private async asked(
    channelId: string,
    pollId: string,
    requests: Awaited<ReturnType<Server['ballotTokens']>>['items'],
  ): Promise<number> {
    const synced = await this.p.synced(channelId);
    const people = new Set<string>();
    for (const r of requests) {
      const at = { g: r.generation, e: r.epoch, userId: r.userId };
      const text = requestText(channelId, pollId, r);
      for (const signatureKey of await memberAt(this.p.store, channelId, synced, at))
        if (await mls.signedBy(signatureKey, text, fromBase64(r.signature))) people.add(r.userId);
    }
    return people.size;
  }
}
