// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ProblemError } from '../api/problem';
import { retryOnce } from './queryClient';

test('a read the server refused is not tried again', () => {
  for (const status of [400, 401, 403, 404, 409, 422, 429])
    expect(retryOnce(0, new ProblemError(status, 'refused'))).toBe(false);
});

test('a read that failed otherwise runs once more', () => {
  expect(retryOnce(0, new ProblemError(503, 'unavailable'))).toBe(true);
  expect(retryOnce(0, new DOMException('late', 'TimeoutError'))).toBe(true);
  expect(retryOnce(1, new TypeError('offline'))).toBe(false);
});
