// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What fails in the browser reaches the operators (reportClientError):
// an uncaught error, a rejected promise nobody handled, a page or part an
// error boundary caught, while someone is signed in: the server takes
// reports of a browser session only, so a failure of the sign-in or join
// page, or before the session is known, is dropped here. The server
// scrubs each report of content and identifiers; the page sends only the
// error itself, never what was on the screen.
import { api } from '../../api/client';
import { ProblemError } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { loadedRelease } from '../release/release';

type ClientError = components['schemas']['ClientError'];

/** An error whose message may hold data (the crypto engine's: an id, a
 * key, a decrypted value) carries a fixed reportCode; it is reported by
 * its name and that code, never its message or stack. */
interface Coded extends Error {
  reportCode: string;
}

const isCoded = (error: Error): error is Coded =>
  typeof (error as Partial<Coded>).reportCode === 'string';
export type Kind = ClientError['kind'];

/** A page reports at most this many failures; an error in a loop (a
 * part that fails on every render) would otherwise only meet the
 * server's limit. */
export const maxReports = 10;

const sent = new Set<string>();
/** Whether someone is signed in (watchClientErrors); until known, no one. */
let signedIn: () => boolean = () => false;

/** Reports a failure once per page: the same kind, name and message again
 * is the same failure. Reporting never fails the page. */
export function reportClientError(
  kind: Kind,
  error: unknown,
  at?: { source?: string; line?: number; column?: number },
) {
  if (!signedIn()) return;
  const report = reportOf(kind, error, at);
  const key = `${kind}|${report.name ?? ''}|${report.message ?? ''}`;
  if (sent.has(key) || sent.size >= maxReports) return;
  sent.add(key);
  void api.POST('/client-errors', { body: report }).catch(() => undefined);
}

/** Reports a page that failed to start, before anyone is known to be
 * signed in: the server takes it if the browser holds a session, and
 * refuses it otherwise. */
export function reportStartFailure(error: unknown) {
  void api.POST('/client-errors', { body: reportOf('error', error) }).catch(() => undefined);
}

/** Forgets what this page reported, and who is signed in, for tests. */
export function resetClientErrors() {
  sent.clear();
  signedIn = () => false;
}

/** Reports the page's failures from now on while `isSignedIn` says
 * someone is: its uncaught errors and unhandled rejections here, and what
 * reportClientError is given. */
export function watchClientErrors(isSignedIn: () => boolean, target: Window = window) {
  signedIn = isSignedIn;
  target.addEventListener('error', (event) => {
    reportClientError('error', event.error ?? event.message, {
      source: event.filename,
      line: event.lineno,
      column: event.colno,
    });
  });
  target.addEventListener('unhandledrejection', (event) => {
    reportClientError('rejection', event.reason);
  });
}

/** The report of error, within the contract's lengths; the page's path
 * without its query or fragment (an invitation's secret). */
function reportOf(
  kind: Kind,
  error: unknown,
  at?: { source?: string; line?: number; column?: number },
): ClientError {
  const report: ClientError = {
    kind,
    page: window.location.pathname.slice(0, 1000),
    release: loadedRelease().slice(0, 64),
  };
  if (error instanceof Error && isCoded(error)) {
    report.name = error.name.slice(0, 100);
    report.message = error.reportCode.slice(0, 1000);
  } else if (error instanceof Error) {
    report.name = error.name.slice(0, 100);
    report.message = error.message.slice(0, 1000);
    if (error.stack) report.stack = error.stack.slice(0, 4000);
  } else if (typeof error === 'string') {
    report.message = error.slice(0, 1000);
  }
  if (error instanceof ProblemError && error.requestId)
    report.requestId = error.requestId.slice(0, 128);
  if (at?.source) report.source = at.source.replace(/[?#].*$/s, '').slice(0, 1000);
  if (at?.line) report.line = at.line;
  if (at?.column) report.column = at.column;
  return report;
}
