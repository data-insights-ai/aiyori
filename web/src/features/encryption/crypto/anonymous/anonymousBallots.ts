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
  keepPollKeys,
  memberAt,
  placeOf,
  pollKeys,
  pollKeysOf,
  resultKey,
  secretAt,
} from '../groups';
import * as mls from '../mls';
import type { Payload, Sender } from '../payload';
import { Conflict, Refused, type SealedPollModes, type Server } from '../server';
import { type Store, getJson, putJson } from '../store';
import { seal } from './box';
import { type Count, count, pollCode } from './count';
import { sendAt } from './delay';
import { ask, keyOf, unblind } from './token';
import { type MyVote, type Vote, keepVote, settle, standing, voteOf, votes } from './vote';

/** This device cannot vote: it holds no secret or no sound key of the
 * poll, does not know its sender, or another device of the person took the
 * token. */
export class CannotVote extends Error {
  constructor(why: string) {
    super(why);
    this.name = 'CannotVote';
  }
}

/** How long past its time a ballot still goes at once. A browser fires a
 * page's timer up to a minute late in the background; one later than this
 * comes from a machine that slept, whose person is back just now. */
const lateMs = 2 * 60_000;

/** The bytes a member's device signs to ask for a token: what it asks for,
 * the digest of the poll it was shown, and where its group is. */
export const requestText = (
  channelId: string,
  pollId: string,
  r: { generation: number; epoch: number; digest: string; blinded: string },
) =>
  new TextEncoder().encode(
    `aiyori ballot token request\n${channelId}\n${pollId}\n${r.digest}\n${String(r.generation)}:${String(r.epoch)}\n${r.blinded}`,
  );

/** Whether the server judged the ballot: the poll closed or its box holds
 * another of this token (409), or it does not verify (422). Any other
 * answer is of the way there (a slow connection's 408, a limit's 429, a
 * proxy's 403, a release without the route) and must not cost the vote;
 * the poll's closing ends the attempts. */
const refusedForGood = (e: unknown) =>
  e instanceof Conflict || (e instanceof Refused && e.status === 422);

const unsoundToken = 'the server signed with another key than the poll’s';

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
      message: (
        channelId: string,
        id: string,
      ) => Promise<{ payload: Payload; sender: Sender } | undefined>;
    },
  ) {}

  /** The keys of an anonymous poll sealed at a place. */
  private async keysOf(payload: Payload, at: Place | undefined) {
    if (!payload.poll?.anonymous || !at) return undefined;
    const secret = await secretAt(this.p.store, 'anonymous ballot', payload.channelId, at);
    return secret === undefined ? undefined : pollKeysOf(secret, payload);
  }

  /** Keeps the keys of an anonymous poll whose message was sealed at a
   * place. */
  async keepKeys(payload: Payload, at: Place | undefined) {
    const keys = await this.keysOf(payload, at);
    const { channelId, id, poll } = payload;
    if (!keys || !poll?.anonymous) return;
    const { closesAt } = poll.anonymous;
    await keepPollKeys(this.p.store, channelId, { id, closesAt }, keys);
  }

  /** What the server is told of a poll as its message is sealed at a
   * place: an anonymous one's digest too, by which it refuses a request
   * for a token of another poll. */
  async modesOf(payload: Payload, at: Place, modes: SealedPollModes) {
    const keys = await this.keysOf(payload, at);
    return keys ? { ...modes, digest: keys.digest } : modes;
  }

  /** The poll as its author sealed it, the only word on its key, its modes
   * and its closing time: what the server says of them counts for nothing.
   * Undefined without its keys. */
  private async poll(channelId: string, pollId: string) {
    const message = await this.p.message(channelId, pollId);
    const content = message?.payload.poll;
    const kept = await pollKeys(this.p.store, channelId, pollId);
    if (!content?.anonymous || !kept) return undefined;
    const { publicKey: spki, votes: mode, closesAt } = content.anonymous;
    const publicKey = await keyOf(spki);
    if (!publicKey) return undefined;
    return {
      channelId,
      pollId,
      secret: fromBase64(kept.secret),
      digest: kept.digest,
      /** Whether a trusted device of a member sealed it. */
      verified: message?.sender.verified === true,
      publicKey,
      options: content.options.length,
      multiple: content.multiple,
      changeable: mode === 'changeable',
      closesAt: Date.parse(closesAt),
    };
  }

  /** The poll, for a vote: CannotVote where this device cannot tell whose
   * poll it is, Conflict once it closed. */
  private async votable(channelId: string, pollId: string) {
    const poll = await this.poll(channelId, pollId);
    if (!poll) throw new CannotVote('no secret of this poll');
    if (!poll.verified) throw new CannotVote('the poll’s sender is not verified');
    if (Date.now() >= poll.closesAt) throw new Conflict('the poll closed');
    return poll;
  }

  /** Votes, or changes the vote: takes the token if there is none, seals
   * the choice and keeps the ballot for send. Conflict once the poll closed
   * or where a vote stands and may not change. It answers whether it asked
   * the server for the token: a changed vote asks for nothing. */
  async vote(channelId: string, pollId: string, choice: string[]): Promise<boolean> {
    const poll = await this.votable(channelId, pollId);
    if (!validChoice(poll, choice)) throw new Error('no choice of this poll');
    const before = await voteOf(this.p.store, pollId);
    if (before?.unsound) throw new CannotVote(unsoundToken);
    if (before?.ballot && !poll.changeable) throw new Conflict('the vote is final');
    const { vote, holder } = await this.holder(poll, before ?? (await this.fresh(poll)));
    // A revision goes up only once the server may have seen the last one:
    // a first ballot of a higher one would say its voter changed their mind.
    const last = vote.ballot?.revision ?? 0;
    const revision = vote.ballot && !vote.tried ? last : last + 1;
    const keys = { key: vote.key, signKey: fromBase64(vote.signKey), ...holder };
    const ballot = await seal(poll, keys, revision, choice);
    const due = sendAt(Date.now(), poll.closesAt);
    const next: Vote = { ...vote, holder, choice, ballot, due };
    delete next.asked;
    delete next.tried;
    delete next.late;
    await keepVote(this.p.store, pollId, next);
    return !before?.holder;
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
   * the same request, so a lost answer costs no vote.
   *
   * unblind verifies the token, and anonymity rests on that. With a key
   * made for it (p - 1 divisible by e) the request tells the residue class
   * of its message, by which the server could know the ballot again. A
   * valid signature exists only where that class is the trivial one, the
   * same for all who vote. So a token that fails is not used, and no other
   * is asked for: such a key is unsound, and each request tells more. */
  private async holder(
    poll: { channelId: string; pollId: string; digest: string; publicKey: CryptoKey },
    vote: Vote,
  ) {
    if (vote.holder) return { vote, holder: vote.holder };
    const { pollId, publicKey } = poll;
    const asked = vote.asked ?? (await ask(publicKey, pollId, vote.key));
    await keepVote(this.p.store, pollId, { ...vote, asked });
    const blindSignature = await this.token(poll, asked.blinded);
    const rest = { ...vote };
    delete rest.asked;
    const token = await unblind(publicKey, { pollId, key: vote.key }, asked, blindSignature).catch(
      async () => {
        await keepVote(this.p.store, pollId, { ...rest, unsound: true });
        throw new CannotVote(unsoundToken);
      },
    );
    const holder = { randomizer: asked.randomizer, token };
    await keepVote(this.p.store, pollId, { ...rest, holder });
    return { vote: rest, holder };
  }

  /** Asks for the token as this device, in the group's epoch now. */
  private async token(
    { channelId, pollId, digest }: { channelId: string; pollId: string; digest: string },
    blinded: string,
  ): Promise<string> {
    const { device, server } = this.p;
    for (let attempt = 0; attempt < 4; attempt++) {
      const { g: generation, e: epoch } = placeOf((await this.p.synced(channelId)).state);
      const text = requestText(channelId, pollId, { generation, epoch, digest, blinded });
      const signature = toBase64(await mls.signWith(device.signKey, text));
      const { deviceId } = device;
      try {
        const r = { deviceId, generation, epoch, digest, blinded, signature };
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
      if (vote?.unsound) return { choice: [], state: 'unsound' };
      if (!(await this.poll(channelId, pollId))) return { choice: [], state: 'cannot' };
      return { choice: [], state: vote ? 'unfinished' : 'none' };
    }
    return standing(vote);
  }

  /** The code of the poll this device was shown; undefined without its
   * keys. */
  async code(channelId: string, pollId: string): Promise<string | undefined> {
    const keys = await pollKeys(this.p.store, channelId, pollId);
    return keys && pollCode({ pollId, digest: keys.digest });
  }

  /** Sends the ballots whose time came, and answers when to look again;
   * undefined when none waits. What came due while Aiyori was closed or the
   * machine slept waits anew: sent as the person comes back it would be
   * theirs for all to see, two of them together each other's voter's. */
  async send(): Promise<number | undefined> {
    const now = Date.now();
    const waiting = [...(await votes(this.p.store, now))].filter(([, v]) => v.due !== undefined);
    const first = !this.started;
    this.started = true;
    let next: number | undefined;
    for (const [pollId, vote] of waiting) {
      let due = vote.due;
      if (due !== undefined && due <= now) {
        const slept = first || now - due > lateMs;
        due = slept && now < vote.closesAt ? sendAt(now, vote.closesAt) : undefined;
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
    await keepVote(this.p.store, pollId, { ...vote, tried: true, unanswered: true });
    try {
      await this.p.server.castAnonymousBallot(pollId, vote.ballot);
    } catch (e) {
      if (refusedForGood(e)) {
        await keepVote(this.p.store, pollId, { ...rest, tried: true, late: true });
        return undefined;
      }
      const due = sendAt(Date.now(), vote.closesAt);
      await keepVote(this.p.store, pollId, { ...vote, tried: true, unanswered: true, due });
      return due;
    }
    delete rest.unanswered;
    const taken = { revision: vote.ballot.revision, choice: vote.choice ?? [] };
    await keepVote(this.p.store, pollId, { ...rest, tried: true, taken });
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
    const { asked, others } = await this.asked(poll, requests.items);
    const vote = await voteOf(store, pollId);
    const box = { ballots, asked, others, erased: requests.erased };
    const { result, own } = await count(poll, box, vote && { key: vote.key, taken: vote.taken });
    if (vote?.ballot && !tooFew && standing(vote).state !== 'sent')
      await settle(store, pollId, vote, own);
    // A split stays too: a list the server mends later is no sound result.
    if (result.state === 'counted' || result.state === 'split')
      await putJson(store, resultKey(channelId, pollId), result);
    return result;
  }

  /** How many members' devices asked for a token of this poll, and how many
   * of another they were shown in its place: each request signed by a
   * device that was the member's in the epoch it names, one per member. */
  private async asked(
    { channelId, pollId, digest }: { channelId: string; pollId: string; digest: string },
    requests: Awaited<ReturnType<Server['ballotTokens']>>['items'],
  ): Promise<{ asked: number; others: number }> {
    const synced = await this.p.synced(channelId);
    const people = new Set<string>();
    const others = new Set<string>();
    for (const r of requests) {
      const at = { g: r.generation, e: r.epoch, userId: r.userId };
      const text = requestText(channelId, pollId, r);
      for (const signatureKey of await memberAt(this.p.store, channelId, synced, at))
        if (await mls.signedBy(signatureKey, text, fromBase64(r.signature)))
          (r.digest === digest ? people : others).add(r.userId);
    }
    return { asked: people.size, others: others.size };
  }
}
