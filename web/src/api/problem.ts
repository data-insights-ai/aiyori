// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** An API error as problem details; `status` drives what the page shows,
 * `type` tells apart the refusals a page acts on in ways of their own (a
 * taken name, a stale version), `requestId` (the answer's X-Request-Id)
 * finds the call in the server's log. */
export class ProblemError extends Error {
  constructor(
    readonly status: number,
    title: string,
    readonly requestId?: string,
    readonly type?: string,
  ) {
    super(title);
  }

  /** Whether the problem is of the type named `name`. */
  is(name: string): boolean {
    return this.type === problemType(name);
  }
}

/** What went wrong, said by the text of `key`: for a cause the page knows
 * better than the server's answer (ErrorText shows it). */
export class Explained extends Error {
  constructor(readonly key: string) {
    super(key);
    this.name = 'Explained';
  }
}

/** The call did not reach the server: the network dropped or changed
 * (fetch's TypeError), or something in front answered for it, as for a
 * server that is restarting (a failure without a problem of the server's
 * own; client.ts decides it).
 * Nothing about the request is wrong; the same call works once the
 * connection is back, so reads run again then (status.ts) and the page
 * says so instead of "Something went wrong" (ErrorText). */
export class Unreachable extends Error {
  constructor(cause: unknown) {
    super('the server could not be reached', { cause });
    this.name = 'Unreachable';
  }
}

/** Whether a call failed for want of an answer: it did not reach the
 * server, or the server did not begin to answer in time (client.ts,
 * answerTimeout). */
export const unanswered = (error: unknown): boolean =>
  error instanceof Unreachable || (error instanceof DOMException && error.name === 'TimeoutError');

/** Throws the problem an API call answered, for TanStack Query to hold. */
export function fail(
  error: { status: number; title: string; type?: string },
  response: Response,
): never {
  throw new ProblemError(
    error.status || response.status,
    error.title,
    response.headers.get('X-Request-Id') ?? undefined,
    error.type,
  );
}

type Answered = { status: number; title: string; type?: string };

/** The problem Aiyori's server answered; undefined for a failure of
 * something in between, which says nothing of the request, so nobody may
 * act on it for good. The server's has a type of its own and the status it
 * was sent with. */
export function serversProblem(error: unknown, response: Response): Answered | undefined {
  if (typeof error !== 'object' || error === null) return undefined;
  const { status, type } = error as Partial<Answered>;
  const own = typeof type === 'string' && type.startsWith(problemType(''));
  return own && status === response.status ? (error as Answered) : undefined;
}

/** Whether the server answered that nobody is signed in, on which the page
 * forgets the person. A 401 of something in between (a proxy with a
 * sign-in of its own) does not say who is: it throws Unreachable. */
export function nobodySignedIn(error: unknown, response: Response): boolean {
  if (response.status !== 401) return false;
  if (serversProblem(error, response)) return true;
  throw new Unreachable(new Error('the 401 is not the server’s'));
}

/** The type of the problems named `name` (docs/reference/problems.md): a
 * client decides by the type, never by the detail's text. */
export function problemType(name: string): string {
  return `https://github.com/data-insights-ai/aiyori/blob/main/docs/reference/problems.md#${name}`;
}

/** Whether a problem is the server's refusal of a stale session
 * (sign-in-again), not one for a missing right. */
export function isSignInAgain(problem: { type?: string }): boolean {
  return problem.type === problemType('sign-in-again');
}

/** The person declined a question a change needed (confirming who they
 * are): nothing happened, so ErrorText shows nothing. */
export class Declined extends Error {
  constructor() {
    super('declined');
    this.name = 'Declined';
  }
}
