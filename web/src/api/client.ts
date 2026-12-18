// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import createClient from 'openapi-fetch';

import { Unreachable } from './problem';
import type { paths } from './schema.gen';

// The typed client of api/openapi.yaml. Types come from schema.gen.ts
// (`pnpm generate`); never write request or response types by hand.
//
// The API is on the page's own origin (docs/adr/0002); the absolute URL
// also works where fetch refuses relative ones (tests in Node). fetch is
// looked up on every call, so the mocks can intercept it after the client
// was created.
const baseUrl = new URL('/api/v1', window.location.origin).href;

/** How long a request waits for the server's answer to begin, read at
 * every request (tests shorten it). Longer than the server's own bound
 * (`limits.RequestTimeout`, 30 s) with room for the way there and back, so
 * a slow request ends with the server's 503 and its problem text, and only
 * a server that does not answer at all ends here. */
export const answerTimeout = { ms: 35_000 };

/** Sends a request that gives up with a TimeoutError when the server has
 * not begun to answer within `answerTimeout`, so a hung server shows an
 * error instead of a page that waits for ever. Only the answer's head is
 * timed: a download goes on as long as its bytes need. A file's upload
 * (`rawBody`, the only body sent as octet-stream) is not timed at all, since
 * its bytes go out before the answer can begin. */
async function fetchWithTimeout(request: Request): Promise<Response> {
  if (request.headers.get('Content-Type') === octetStream) return reach(request);
  const timer = new AbortController();
  const timeout = setTimeout(() => {
    timer.abort(new DOMException('the server did not answer in time', 'TimeoutError'));
  }, answerTimeout.ms);
  try {
    return await reach(request, { signal: AbortSignal.any([request.signal, timer.signal]) });
  } finally {
    clearTimeout(timeout);
  }
}

/** Sends a request; one the network did not carry (fetch's TypeError, in
 * every browser's words) fails as Unreachable, which the page tells apart
 * from a fault. An abort stays what it is. */
async function reach(request: Request, init?: RequestInit): Promise<Response> {
  try {
    return await globalThis.fetch(request, init);
  } catch (error) {
    throw error instanceof TypeError ? new Unreachable(error) : error;
  }
}

export const api = createClient<paths>({ baseUrl, fetch: fetchWithTimeout });

/** The client for work that holds others up while it waits: each request
 * gives up after `timeout.ms`, read at every request (tests shorten it),
 * with a TimeoutError, its answer's body included. */
export function timedClient(timeout: { ms: number }) {
  return createClient<paths>({
    baseUrl,
    fetch: (request) =>
      reach(request, {
        signal: AbortSignal.any([request.signal, AbortSignal.timeout(timeout.ms)]),
      }),
  });
}

/** The optional query fields of a searched, paged list: an empty search
 * and the first page send neither. */
export function searchPage(q: string, cursor: string | undefined) {
  return { ...(q === '' ? {} : { q }), ...(cursor === undefined ? {} : { cursor }) };
}

const octetStream = 'application/octet-stream';

/** The request options that send a file's bytes as they are; the server
 * detects the type itself. The contract types a binary body as a string
 * (openapi-typescript's format: binary); the body here only marks that
 * one is sent, and the serializer hands fetch the file itself. */
export function rawBody(file: Blob) {
  return {
    body: '',
    bodySerializer: (): Blob => file,
    headers: { 'Content-Type': octetStream },
  };
}
