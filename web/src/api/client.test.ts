// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { answerTimeout, api, rawBody, timedClient } from './client';
import { Unreachable } from './problem';

// A server stands in as a stubbed fetch: one that never answers, or answers
// after `ms`, unless the request's signal gives up first.
function serverAnswering(after: number | 'never', status = 200) {
  vi.stubGlobal('fetch', (request: Request, init?: RequestInit) => {
    const signal = init?.signal ?? request.signal;
    return new Promise<Response>((resolve, reject) => {
      signal.addEventListener('abort', () => {
        reject(signal.reason as Error);
      });
      if (after !== 'never')
        setTimeout(() => {
          resolve(Response.json(null, { status }));
        }, after);
    });
  });
}

async function withTimeout(ms: number, run: () => Promise<void>) {
  const before = answerTimeout.ms;
  answerTimeout.ms = ms;
  try {
    await run();
  } finally {
    answerTimeout.ms = before;
  }
}

test('a request whose answer does not begin gives up with a TimeoutError', async () => {
  serverAnswering('never');
  await withTimeout(20, async () => {
    await expect(api.GET('/me')).rejects.toMatchObject({ name: 'TimeoutError' });
  });
});

test('an answer that began in time is read to its end', async () => {
  serverAnswering(0);
  // The default timeout: a short one could pass before a busy machine
  // runs the answer.
  const { response } = await api.GET('/me');
  expect(response.ok).toBe(true);
});

test('a file’s upload is not timed', async () => {
  serverAnswering(60, 201);
  await withTimeout(20, async () => {
    const { response } = await api.POST('/channels/{channelId}/attachments', {
      params: { path: { channelId: 'c1' }, query: { name: 'x.txt' } },
      ...rawBody(new File(['x'], 'x.txt')),
    });
    expect(response.status).toBe(201);
  });
});

// fetch rejects with a TypeError when the request did not reach the
// server at all (a dropped network, a refused connection): the page says
// so in its own words instead of "Something went wrong".
test('a request the network did not carry fails as Unreachable', async () => {
  vi.stubGlobal('fetch', () => Promise.reject(new TypeError('Failed to fetch')));
  await expect(api.GET('/me')).rejects.toBeInstanceOf(Unreachable);
  await expect(timedClient({ ms: 1000 }).GET('/me')).rejects.toBeInstanceOf(Unreachable);
  await expect(
    api.POST('/channels/{channelId}/attachments', {
      params: { path: { channelId: 'c1' }, query: { name: 'x.txt' } },
      ...rawBody(new File(['x'], 'x.txt')),
    }),
  ).rejects.toBeInstanceOf(Unreachable);
});
