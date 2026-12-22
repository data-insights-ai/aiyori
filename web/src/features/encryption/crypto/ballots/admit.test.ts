// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Every check one listed ballot passes before a device counts it
// (docs/explanation/documents-and-polls.md, "Polls, sealed"), each failing on its own; opened just now or
// kept, a ballot is the same input to the same function.
import type { Known } from '../trust';
import { type Found, type PollPlace, admit } from './admit';
import type { Envelope } from './seal';

const poll: PollPlace = { id: 'poll-1', g: 1, e: 4, options: 3, multiple: false };
const env: Envelope = { v: 1, g: 1, e: 4, l: 0, n: '', c: '', s: '' };
const trustNow: Known = new Map([['ada-phone', { userId: 'ada', signatureKey: '' }]]);

function opened(over: { verified?: boolean; pollId?: string; choice?: string[] } = {}): Found {
  return {
    sender: { userId: 'ada', deviceId: 'ada-phone', verified: over.verified ?? true },
    ballot: { pollId: over.pollId ?? poll.id, choice: over.choice ?? ['2'], at: 1 },
  };
}

type Input = Parameters<typeof admit>[0];
const base: Input = { rowUserId: 'ada', env, poll, trustNow, found: opened() };

test('a ballot that passes every check counts its choice', () => {
  expect(admit(base)).toEqual({ state: 'counted', choice: ['2'], at: 1 });
});

test.each<[string, Partial<Input>, string]>([
  ['bytes with no ballot envelope', { env: undefined }, 'no ballot'],
  ['an envelope of an earlier generation', { env: { ...env, g: 0, e: 9 } }, 'before its poll'],
  ['an envelope of an earlier epoch', { env: { ...env, e: 3 } }, 'before its poll'],
  ['bytes that open as no ballot', { found: 'notBallot' }, 'no ballot'],
  ['another voter’s ballot under this row', { rowUserId: 'mallory' }, 'not its voter'],
  [
    'a device not trusted when it sealed',
    { found: opened({ verified: false }) },
    'not trusted then',
  ],
  ['a device not trusted now', { trustNow: new Map() }, 'not trusted now'],
  ['another poll’s ballot', { found: opened({ pollId: 'poll-2' }) }, 'another poll'],
  ['nothing chosen', { found: opened({ choice: [] }) }, 'no valid choice'],
  ['an option the poll lacks', { found: opened({ choice: ['4'] }) }, 'no valid choice'],
  ['no option value', { found: opened({ choice: ['x'] }) }, 'no valid choice'],
  ['a leading zero', { found: opened({ choice: ['01'] }) }, 'no valid choice'],
  ['two on a single choice', { found: opened({ choice: ['1', '2'] }) }, 'no valid choice'],
])('%s is dropped', (_, over, why) => {
  expect(admit({ ...base, ...over })).toEqual({ state: 'dropped', why });
});

test('one option twice is dropped on a multiple-choice poll, several count', () => {
  const several = { ...poll, multiple: true };
  const twice = admit({ ...base, poll: several, found: opened({ choice: ['1', '1'] }) });
  expect(twice).toEqual({ state: 'dropped', why: 'no valid choice' });
  const both = admit({ ...base, poll: several, found: opened({ choice: ['1', '3'] }) });
  expect(both).toMatchObject({ state: 'counted', choice: ['1', '3'] });
});

test.each<[string, Partial<Input>]>([
  ['without a sync just now, even a kept ballot', { trustNow: undefined }],
  ['without its poll’s epoch', { poll: undefined }],
  ['that it cannot open', { found: 'unopened' }],
])('a device counts no ballot %s, and says it cannot open it', (_, over) => {
  expect(admit({ ...base, ...over })).toEqual({ state: 'unopened' });
});
