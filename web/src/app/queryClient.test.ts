// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ProblemError, Unreachable } from '../api/problem';
import { retryRead } from './queryClient';

test('a read the server refused is not tried again', () => {
  for (const status of [400, 401, 403, 404, 409, 422, 429])
    expect(retryRead(0, new ProblemError(status, 'refused'))).toBe(false);
});

test('a read that failed otherwise runs once more', () => {
  expect(retryRead(0, new ProblemError(500, 'broken'))).toBe(true);
  expect(retryRead(0, new DOMException('late', 'TimeoutError'))).toBe(true);
  expect(retryRead(1, new ProblemError(500, 'broken'))).toBe(false);
});

// A network that changes or a server that restarts is back within
// seconds: the read waits for it a few times (1, 2 and 4 s, TanStack's
// backoff) instead of saying it failed after the first try.
test('a read that did not reach the server runs again a few times', () => {
  const away = new Unreachable(new TypeError('Failed to fetch'));
  expect(retryRead(2, away)).toBe(true);
  expect(retryRead(3, away)).toBe(false);
});
