// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { waitFor } from '@testing-library/react';

import { api } from '../../api/client';
import { ProblemError } from '../../api/problem';
import { clientErrors } from '../../mocks/clientErrors';
import {
  maxReports,
  reportClientError,
  resetClientErrors,
  watchClientErrors,
} from './clientErrors';

/** A page that watches its failures, signed in or not, on its own target. */
function watching(signedIn: boolean) {
  const target = new EventTarget() as unknown as Window;
  watchClientErrors(() => signedIn, target);
  return target;
}

beforeEach(() => {
  resetClientErrors();
  clientErrors.length = 0;
});

test('nothing is reported before sign-in: the server takes a browser session only', () => {
  const post = vi.spyOn(api, 'POST');
  const target = watching(false);
  reportClientError('boundary', new Error('sign-in failed'));
  target.dispatchEvent(new ErrorEvent('error', { error: new Error('uncaught') }));
  expect(post).not.toHaveBeenCalled();
  post.mockRestore();
});

test('a failure is reported once, with the page path and the failed call, never the query or fragment', async () => {
  watching(true);
  window.history.pushState({}, '', '/join?invite=secret#token');
  const error = new ProblemError(500, 'Internal Server Error', 'req-42');
  reportClientError('boundary', error);
  reportClientError('boundary', error);
  await waitFor(() => {
    expect(clientErrors).toHaveLength(1);
  });
  expect(clientErrors[0]).toMatchObject({
    kind: 'boundary',
    message: 'Internal Server Error',
    page: '/join',
    requestId: 'req-42',
    release: 'dev',
  });
  window.history.pushState({}, '', '/');
});

test('a page reports at most maxReports failures', async () => {
  watching(true);
  for (let i = 0; i < maxReports + 5; i++)
    reportClientError('error', new Error(`failure ${String(i)}`));
  await waitFor(() => {
    expect(clientErrors).toHaveLength(maxReports);
  });
});

test('uncaught errors and unhandled rejections are reported', async () => {
  const target = watching(true);
  target.dispatchEvent(
    new ErrorEvent('error', {
      error: new TypeError("Cannot read properties of undefined (reading 'map')"),
      filename: 'https://chat.example/assets/index-abc.js?v=1',
      lineno: 1,
      colno: 2345,
    }),
  );
  const rejection = new Event('unhandledrejection') as Event & { reason: unknown };
  rejection.reason = new Error('lost');
  target.dispatchEvent(rejection);
  await waitFor(() => {
    expect(clientErrors).toHaveLength(2);
  });
  expect(clientErrors).toContainEqual(
    expect.objectContaining({
      kind: 'error',
      name: 'TypeError',
      source: 'https://chat.example/assets/index-abc.js',
      line: 1,
      column: 2345,
    }),
  );
  expect(clientErrors).toContainEqual(
    expect.objectContaining({ kind: 'rejection', message: 'lost' }),
  );
});

test('an error that may hold data is reported by its name and code only', async () => {
  watching(true);
  const error = Object.assign(new Error('decrypted: hello'), {
    name: 'Conflict',
    reportCode: 'crypto-engine',
  });
  reportClientError('rejection', error);
  await waitFor(() => {
    expect(clientErrors).toHaveLength(1);
  });
  expect(clientErrors[0]).toMatchObject({ name: 'Conflict', message: 'crypto-engine' });
  expect(clientErrors[0]).not.toHaveProperty('stack');
});
