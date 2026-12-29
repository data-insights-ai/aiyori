// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Anonymous sealed polls on the server in memory, with the server's rules
// (issueBallotToken, castAnonymousBallot): a token per member, no list
// before the poll closed. A test reaches into the box as a lying server
// would.
import {
  type AnonymousBallot,
  type BallotTokenRequest,
  Conflict,
  Refused,
  type SealedPollModes,
  type Server,
} from '../server';

type MemberRequest = BallotTokenRequest & { userId: string };

/** A poll's tokens and ballots with its signing key; a test brings the
 * mock server's (chat/mocks/pollState). */
export interface BallotBox {
  readonly requests: MemberRequest[];
  readonly ballots: AnonymousBallot[];
  /** Signs whatever it is given, as a lying server. */
  sign: (blinded: string) => Promise<string>;
  issue: (request: MemberRequest) => Promise<string | undefined>;
  cast: (ballot: AnonymousBallot) => boolean;
}

export interface AnonymousPoll {
  box: BallotBox;
  digest: string | undefined;
  closesAt: number;
  /** Accounts deleted since they asked for a token. */
  erased: number;
  /** What a ballot is answered in place of being taken. */
  refusal?: Error;
}

interface World {
  ballotBoxes: Map<string, BallotBox>;
  anonymousPolls: Map<string, AnonymousPoll>;
}

export function addPoll(w: World, pollId: string, modes: SealedPollModes | undefined) {
  const box = w.ballotBoxes.get(modes?.keyId ?? '');
  if (!box || modes?.closesAt === undefined) return;
  w.anonymousPolls.set(pollId, {
    box,
    digest: modes.digest,
    closesAt: Date.parse(modes.closesAt),
    erased: 0,
  });
}

/** What a person's server answers of anonymous polls. */
export function anonymousPolls(
  w: World,
  userId: string,
): Pick<Server, 'issueBallotToken' | 'castAnonymousBallot' | 'anonymousBallots' | 'ballotTokens'> {
  const poll = (pollId: string, open: boolean) => {
    const p = w.anonymousPolls.get(pollId);
    if (!p || Date.now() < p.closesAt !== open) throw new Conflict('open or closed');
    return p;
  };
  return {
    async issueBallotToken(pollId, { generation, epoch, digest, blinded, signature }) {
      const p = poll(pollId, true);
      if (digest !== p.digest) throw new Refused(422, 'another poll');
      const signed = await p.box.issue({ userId, generation, epoch, digest, blinded, signature });
      if (signed === undefined) throw new Conflict('a second token');
      return signed;
    },
    castAnonymousBallot(pollId, ballot) {
      return new Promise((resolve) => {
        const { box, refusal } = poll(pollId, true);
        if (refusal) throw refusal;
        if (!box.cast(ballot)) throw new Conflict('a later revision');
        resolve();
      });
    },
    anonymousBallots: (pollId) =>
      new Promise((resolve) => {
        // A server that keeps no minimum: the device has its own.
        resolve({ items: [...poll(pollId, false).box.ballots], tooFew: false });
      }),
    ballotTokens: (pollId) =>
      new Promise((resolve) => {
        const { box, erased } = poll(pollId, false);
        resolve({ items: [...box.requests], erased });
      }),
  };
}
