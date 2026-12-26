// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What the crypto engine acts on for good, erasing keys or giving up, is
// the server's word alone, never that of a proxy in between.
import { problemType } from '../../api/problem';
import { problem } from '../../mocks/problem';
import { apiServer } from './apiServer';
import { BackupFull, Conflict, MemoryStore, Refused } from './crypto';
import { erasingOnLeave } from './crypto/groups/epochSecrets';
import { fromWire, toWire } from './crypto/rpc';

afterEach(() => {
  vi.restoreAllMocks();
});

const json = 'application/problem+json';

/** The next calls are answered so, by whoever is on the way. */
function answers(status: number, body: string, type = json) {
  const headers = { 'Content-Type': type, 'Content-Length': String(body.length) };
  vi.spyOn(globalThis, 'fetch').mockImplementation(() =>
    Promise.resolve(new Response(body, { status, headers })),
  );
}

/** Failures with the status that are not the server's. */
const foreign = (status: number): [body: string, type: string][] => [
  ['', 'text/plain'],
  ['', json],
  ['<html>Not here</html>', 'text/html'],
  [JSON.stringify({ message: 'no' }), 'application/json'],
  [JSON.stringify({ type: 'about:blank', title: 'x', status }), json],
  [JSON.stringify({ ...problem(status), status: 400 }), json],
];

test.each([
  [409, Conflict],
  [507, BackupFull],
  [404, Refused],
  [422, Refused],
] as const)('only the server’s own problem is a refusal: %i', async (status, kind) => {
  answers(status, JSON.stringify(problem(status)));
  await expect(apiServer.group('channel')).rejects.toBeInstanceOf(kind);
  for (const [body, type] of foreign(status)) {
    answers(status, body, type);
    await expect(apiServer.group('channel')).rejects.toMatchObject({ name: 'Unreachable' });
  }
});

test('a failure is never success, not even an empty one of a call that returns nothing', async () => {
  for (const status of [404, 500] as const)
    for (const [body, type] of foreign(status)) {
      answers(status, body, type);
      await expect(apiServer.pruneEntries(1)).rejects.toMatchObject({ name: 'Unreachable' });
    }
});

test('a channel’s secrets are erased on the server’s word that the person left it, and on nothing else', async () => {
  const key = 'ballotKey:channel:1';
  const store = new MemoryStore();
  await store.put(key, new Uint8Array([1]));
  // As the worker's engine gets it: the page's error, sent over.
  const ask = () =>
    erasingOnLeave(store, 'channel', () =>
      apiServer.group('channel').catch((e: unknown) => {
        throw fromWire(toWire(e));
      }),
    );
  const others: [status: number, body: string, type: string][] = [
    ...foreign(404).map(([body, type]): [number, string, string] => [404, body, type]),
    [404, JSON.stringify({ ...problem(404), type: problemType('switched-off') }), json],
    [403, JSON.stringify(problem(403)), json],
    [500, '', 'text/plain'],
  ];
  for (const [status, body, type] of others) {
    answers(status, body, type);
    await expect(ask()).rejects.toThrow();
    expect(await store.get(key)).toBeDefined();
  }
  answers(404, JSON.stringify(problem(404)));
  await expect(ask()).rejects.toThrow();
  expect(await store.get(key)).toBeUndefined();
});

const ballot = {
  key: 'k',
  randomizer: 'r',
  token: 't',
  revision: 1,
  nonce: 'n',
  ciphertext: 'c',
  signature: 's',
};

// The one request that must not say whose it is.
test('an anonymous ballot goes without the session, a referrer or a header of the app’s', async () => {
  const sent = vi
    .spyOn(globalThis, 'fetch')
    .mockResolvedValue(new Response(undefined, { status: 204 }));
  await apiServer.castAnonymousBallot('poll', ballot);
  expect(sent).toHaveBeenCalledTimes(1);
  const [request, init] = sent.mock.calls[0] ?? [];
  if (!(request instanceof Request)) throw new Error('no request');
  expect(Object.keys(init ?? {})).toEqual(['signal']);
  expect(request).toMatchObject({
    credentials: 'omit',
    referrerPolicy: 'no-referrer',
    cache: 'no-store',
  });
  expect([...request.headers]).toEqual([['content-type', 'application/json']]);
  expect(await request.json()).toEqual({ pollId: 'poll', ballot });
});

test('a ballot whose failure is not the server’s was not refused', async () => {
  for (const status of [403, 408, 429, 502, 503])
    for (const [body, type] of foreign(status)) {
      answers(status, body, type);
      await expect(apiServer.castAnonymousBallot('poll', ballot)).rejects.toMatchObject({
        name: 'Unreachable',
      });
    }
});
