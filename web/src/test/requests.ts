// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { server } from '../mocks/server';

/** Records the requests of `methods` the mocks answer, as path and query
 * without the API's base, until stop: what a test measures a refetch, or a
 * write that must not happen, by. */
export function recordRequests(methods: readonly string[]): {
  asked: string[];
  stop: () => void;
} {
  const asked: string[] = [];
  const heard = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (methods.includes(request.method))
      asked.push(url.pathname.replace('/api/v1', '') + url.search);
  };
  server.events.on('response:mocked', heard);
  return {
    asked,
    stop: () => {
      server.events.removeListener('response:mocked', heard);
    },
  };
}

/** Records the GET requests the mocks answer (recordRequests). */
export function recordGets(): { asked: string[]; stop: () => void } {
  return recordRequests(['GET']);
}

/** A promise and the call that settles it: a request a test holds back
 * until it lets it go, or a moment the test waits for. */
export function signal(): { when: Promise<void>; done: () => void } {
  let done = () => {};
  const when = new Promise<void>((resolve) => {
    done = resolve;
  });
  return { when, done };
}
