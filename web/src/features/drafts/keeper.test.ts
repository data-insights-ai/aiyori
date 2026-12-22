// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { HttpResponse, http } from 'msw';

import { retryWait, tryNow } from '../../api/keepTrying';
import { createQueryClient } from '../../app/queryClient';
import { server } from '../../mocks/server';
import { state } from '../chat/mocks/chatState';
import { accountSignal, forgetAccount, identityKeys } from '../identity';
import { resetIdentityMock } from '../identity/mocks/identity';
import { type DraftPlace, save, storedAt } from './keeper';
import { draftKey } from './queries';

const channelId = state.channels.find((c) => c.name === 'general')?.id ?? '';

/** A place with a text, as its composer hands it to the keeper. */
function placeWith(text: string) {
  const at = { text };
  const place: DraftPlace = {
    channelId,
    threadRootId: undefined,
    account: accountSignal(),
    kept: {
      text: () => at.text,
      replace: (next) => {
        at.text = next;
      },
      unsent: () => at.text,
      settled: () => Promise.resolve(),
    },
  };
  return { at, place };
}

/** The server's drafts, which note what they are asked and hold the first
 * `held` call back until it is let go. */
function drafts(held: 'GET' | 'PUT' | undefined, answer: () => Response) {
  const asked: string[] = [];
  let arrived: () => void = () => undefined;
  let letGo: () => void = () => undefined;
  const reached = new Promise<void>((resolve) => {
    arrived = resolve;
  });
  const open = new Promise<void>((resolve) => {
    letGo = resolve;
  });
  let first = true;
  server.use(
    http.all('/api/v1/drafts', async ({ request }) => {
      const text =
        request.method === 'PUT' ? ((await request.json()) as { markdown: string }).markdown : '';
      asked.push(`${request.method} ${text}`.trim());
      if (request.method === held && first) {
        first = false;
        arrived();
        await open;
        return answer();
      }
      return request.method === 'PUT'
        ? new HttpResponse(null, { status: 204 })
        : HttpResponse.json({ items: [] });
    }),
  );
  return { asked, reached, letGo };
}

const adasDraft = () => HttpResponse.json({ items: [{ markdown: 'on the server' }] });
const away = () =>
  HttpResponse.json({ type: 'about:blank', title: 'away', status: 503 }, { status: 503 });
const taken = () => new HttpResponse(null, { status: 204 });

// Ada's save is under way, or waits to be tried again, as she signs out
// and Bob signs in on the same page: from then on every request is Bob's.
test.each([
  ['the read of her draft', 'GET', adasDraft, ['GET']],
  ['the save', 'PUT', taken, ['GET', 'PUT for Ada only']],
  ['the wait for the next try', 'PUT', away, ['GET', 'PUT for Ada only']],
] as const)('a sign-out during %s ends the save', async (_, held, answer, expected) => {
  resetIdentityMock(true);
  retryWait.ms = answer === away ? 60_000 : 0;
  onTestFinished(() => {
    retryWait.ms = 2000;
  });
  const { asked, reached, letGo } = drafts(held, answer);
  const client = createQueryClient();
  const ada = placeWith('for Ada only');
  const saving = save(client, ada.place);
  await reached;
  if (answer === away) {
    letGo();
    await new Promise((resolve) => setTimeout(resolve, 0));
  }
  await forgetAccount(client);
  client.setQueryData(identityKeys.me, { id: 'bob', displayName: 'Bob' });
  letGo();
  tryNow();
  await saving;
  expect(asked).toEqual(expected);
  expect(ada.at.text).toBe('for Ada only');
  expect(storedAt(ada.place)).toBeUndefined();
  expect(client.getQueryData(draftKey(channelId, undefined))).toBeUndefined();
});

test('the next account’s save at the same place does not wait for the last one’s', async () => {
  resetIdentityMock(true);
  const { asked, reached, letGo } = drafts('PUT', taken);
  const client = createQueryClient();
  const saving = save(client, placeWith('for Ada only').place);
  await reached;
  await forgetAccount(client);
  await save(client, placeWith('from Bob').place);
  expect(asked.at(-1)).toBe('PUT from Bob');
  letGo();
  await saving;
});

test('a composer that goes once its account signed out saves nothing', async () => {
  resetIdentityMock(true);
  const { asked } = drafts(undefined, taken);
  const client = createQueryClient();
  const { place } = placeWith('for Ada only');
  await forgetAccount(client);
  await save(client, place);
  expect(asked).toEqual([]);
});
