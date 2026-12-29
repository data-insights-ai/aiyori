// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A ballot made here once, with a token Aiyori's server signed blindly:
// both sides hold to it (internal/chat/polls/blind/blind_test.go), so
// neither changes a text the other signs or checks.
import { readFileSync } from 'node:fs';

import { signedBy } from '../mls';
import { fromBase64, toBase64 } from '../bytes';
import { pollKeysOf } from '../groups';
import type { AnonymousBallot, BallotTokenRequest } from '../server';
import { requestText } from './anonymousBallots';
import { choiceOf, isSigned } from './box';
import { isToken, keyOf } from './token';

interface Vectors {
  channelId: string;
  pollId: string;
  /** Of the poll below, as the author's device posts it. */
  digest: string;
  publicKey: string;
  request: Omit<BallotTokenRequest, 'digest'> & { requestVerifiesWith: string };
  ballot: Omit<AnonymousBallot, 'key' | 'token'> & {
    ballotVerifiesWith: string;
    unblindedSignature: string;
  };
}

const v = JSON.parse(
  readFileSync('../internal/chat/polls/blind/testdata/vectors.json', 'utf8'),
) as Vectors;
const { channelId, pollId, digest } = v;
const request = { ...v.request, digest };
const { ballotVerifiesWith: key, unblindedSignature: token, ...rest } = v.ballot;
const ballot: AnonymousBallot = { ...rest, key, token };
/** The keys of the poll the ballot is for; its epoch's exporter secret is
 * for this test alone. */
const keys = pollKeysOf(toBase64(new Uint8Array(32).fill(7)), {
  v: 2,
  id: pollId,
  channelId,
  threadRootId: null,
  seq: 1,
  text: 'Lunch?',
  files: [],
  poll: {
    options: ['Pizza', 'Sushi', 'Käse'],
    multiple: true,
    anonymous: {
      publicKey: v.publicKey,
      votes: 'changeable',
      closesAt: '2026-12-01T12:00:00.000Z',
    },
  },
});

test('the request, the token and the ballot of the vectors verify and open', async () => {
  expect((await keys).digest).toBe(digest);
  const secret = fromBase64((await keys).secret);
  const text = requestText(channelId, pollId, request);
  const signed = signedBy(
    fromBase64(request.requestVerifiesWith),
    text,
    fromBase64(request.signature),
  );
  expect(await signed).toBe(true);
  const publicKey = await keyOf(v.publicKey);
  if (!publicKey) throw new Error('no key');
  expect(await isToken(publicKey, { pollId, key: ballot.key }, ballot)).toBe(true);
  expect(await isSigned({ channelId, pollId, digest }, ballot)).toBe(true);
  expect(await choiceOf({ channelId, pollId, digest, secret }, ballot)).toEqual(['1', '2']);
});

test('a ballot moved to another poll, digest or revision is not signed for it', async () => {
  expect(await isSigned({ channelId, pollId: channelId, digest }, ballot)).toBe(false);
  expect(await isSigned({ channelId, pollId, digest: ballot.key }, ballot)).toBe(false);
  expect(await isSigned({ channelId, pollId, digest }, { ...ballot, revision: 4 })).toBe(false);
});
