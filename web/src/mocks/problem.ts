// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A problem details body as the server sends it, of the type of its
// status (docs/reference/problems.md); every mock answers its refusals
// with it.
import { problemType } from '../api/problem';

const types: Partial<Record<number, [name: string, title: string]>> = {
  400: ['invalid-request', 'Invalid request'],
  401: ['unauthenticated', 'Unauthenticated'],
  403: ['forbidden', 'Forbidden'],
  404: ['not-found', 'Not found'],
  409: ['conflict', 'Conflict'],
  410: ['gone', 'Gone'],
  413: ['too-large', 'Too large'],
  422: ['unprocessable', 'Unprocessable'],
  429: ['rate-limited', 'Rate limited'],
  500: ['internal', 'Internal error'],
  502: ['upstream', 'Upstream failed'],
  503: ['unavailable', 'Unavailable'],
  507: ['storage-full', 'Storage full'],
};

type Problem<S extends number> = { type: string; title: string; status: S; detail?: string };

/** The body of an error response with status, and detail when given. */
export function problem<S extends number>(status: S, detail?: string): Problem<S> {
  const known = types[status];
  const type = known ? problemType(known[0]) : 'about:blank';
  const title = known ? known[1] : 'Error';
  return detail === undefined ? { type, title, status } : { type, title, status, detail };
}

/** The server's 409s of types of their own: a name another resource of
 * its place has, a change of a resource that changed meanwhile. */
export function nameTaken(): Problem<409> {
  return { type: problemType('name-taken'), title: 'Name taken', status: 409 };
}

export function versionStale(): Problem<409> {
  return { type: problemType('version-stale'), title: 'Version stale', status: 409 };
}

/** The server's refusal of a change that needs a recent sign-in. */
export function signInAgain(detail: string): Problem<403> {
  return { type: problemType('sign-in-again'), title: 'Sign in again', status: 403, detail };
}
