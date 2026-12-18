// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ProblemError, Unreachable, fail } from './problem';

function thrown(run: () => never): unknown {
  try {
    run();
  } catch (error) {
    return error;
  }
  return undefined;
}

// While the server restarts the proxy answers 502, 503 or 504 with a page
// of its own: the call did not reach the server. A 503 the server sent
// itself (a request that took too long) is its problem, as before.
test('a proxy’s answer for a server that is away is Unreachable', () => {
  for (const status of [502, 503, 504]) {
    const error = thrown(() => fail('Bad Gateway' as never, new Response('', { status })));
    expect(error).toBeInstanceOf(Unreachable);
  }
  const own = thrown(() =>
    fail({ status: 503, title: 'Service Unavailable' }, new Response('', { status: 503 })),
  );
  expect(own).toBeInstanceOf(ProblemError);
  expect(own).toMatchObject({ status: 503 });
});
