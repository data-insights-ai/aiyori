// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A ballot made here once, with a token Aiyori's server signed blindly:
// both sides hold to it (internal/chat/polls/blind/blind_test.go), so
// neither changes a text the other signs or checks.
import { readFileSync } from 'node:fs';

import { signedBy } from '../mls';
import { fromBase64 } from '../bytes';
import type { AnonymousBallot, BallotTokenRequest } from '../server';
import { requestText } from './anonymousBallots';
import { choiceOf, isSigned } from './box';
import { isToken, keyOf } from './token';

interface Vectors {
  channelId: string;
  pollId: string;
  publicKey: string;
  request: BallotTokenRequest & { requestVerifiesWith: string };
  ballot: Omit<AnonymousBallot, 'key' | 'token'> & {
    ballotVerifiesWith: string;
    unblindedSignature: string;
  };
}

const v = JSON.parse(
  readFileSync('../internal/chat/polls/blind/testdata/vectors.json', 'utf8'),
) as Vectors;
const { channelId, pollId, request } = v;
const { ballotVerifiesWith: key, unblindedSignature: token, ...rest } = v.ballot;
const ballot: AnonymousBallot = { ...rest, key, token };
/** The secret the ballot was sealed under, for this test alone. */
const secret = new Uint8Array(32).fill(7);

test('the request, the token and the ballot of the vectors verify and open', async () => {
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
  expect(await isSigned({ channelId, pollId }, ballot)).toBe(true);
  expect(await choiceOf({ channelId, pollId, secret }, ballot)).toEqual(['1', '2']);
});

test('a ballot moved to another poll or revision is not signed for it', async () => {
  expect(await isSigned({ channelId, pollId: channelId }, ballot)).toBe(false);
  expect(await isSigned({ channelId, pollId }, { ...ballot, revision: 4 })).toBe(false);
});
