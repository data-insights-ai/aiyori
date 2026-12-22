// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeTitle,
  TechnicalDetails,
} from '@data-insights-ai/ui';
import { type QueryClient, QueryClientContext } from '@tanstack/react-query';
import { useContext, useId } from 'react';
import { useTranslation } from 'react-i18next';

import { Declined, Explained, ProblemError, Unreachable } from '../api/problem';
import { saysError } from './failedChanges';

/** What went wrong, in words a person can act on; announced to screen readers (a danger Notice is an alert). A page
 * passes `rejected`, `invalid`, `conflict`, `forbidden` and `limited` when it knows what a request not
 * accepted (400, such as a passkey or an invitation), a rejected entry (422), a clash (409), a refusal (403) or a limit
 * reached (429) means for it; otherwise one that comes too soon says to wait, one the server did not answer in time says so, and one that did not reach
 * the server (Unreachable) says that, not that something went wrong. An error the page cannot
 * name ("Something went wrong") offers "Try again" when a read failed with it: that read runs again. A failed API call
 * names its request id in technical details, closed until asked for, to copy and pass on: it finds
 * the call in the server's log. */
export function ErrorText({
  error,
  rejected,
  invalid,
  conflict,
  forbidden,
  limited,
  inset,
}: {
  error: Error | null;
  rejected?: string;
  invalid?: string;
  conflict?: string;
  forbidden?: string;
  limited?: string;
  /** `surface` lines the words up with the pane it stands in (Notice inset). */
  inset?: 'none' | 'surface';
}) {
  const { t } = useTranslation();
  const client = useContext(QueryClientContext);
  const detailsId = useId();
  if (!error || error instanceof Declined) return null;
  saysError(error);
  const byStatus = {
    ...plainWords(t),
    ...(rejected ? { 400: rejected } : {}),
    ...(forbidden ? { 403: forbidden } : {}),
    ...(invalid ? { 422: invalid } : {}),
    ...(conflict ? { 409: conflict } : {}),
    ...(limited ? { 429: limited } : {}),
  };
  const { text, retry } = saying(error, knownText(error, byStatus, t), client, t);
  const requestId = error instanceof ProblemError ? error.requestId : undefined;
  return (
    <Notice variant="line" tone="danger" {...(inset ? { inset } : {})}>
      <NoticeTitle>{text}</NoticeTitle>
      {requestId && (
        <NoticeBody>
          <TechnicalDetails
            id={detailsId}
            title={t('ui.failure.detailsTitle')}
            toggleLabel={t('ui.failure.details')}
            copyLabel={(label) => t('ui.failure.copy', { label })}
            copiedLabel={t('ui.failure.copied')}
            values={[{ key: 'requestId', label: t('ui.error.requestId'), value: requestId }]}
          />
        </NoticeBody>
      )}
      {retry && (
        <NoticeAction>
          <Button variant="secondary" size="sm" onClick={retry}>
            {t('lists.retry')}
          </Button>
        </NoticeAction>
      )}
    </Notice>
  );
}

/** The words and the retry of an error. A server that did not answer in
 * time (src/api/client.ts), or could not be reached, may answer the next
 * time: a read offers to try again, as for an error the page cannot name.
 * A read that could not reach the server also runs again by itself once
 * the connection is back (status.ts), and its words say so. */
function saying(
  error: Error,
  known: string | undefined,
  client: QueryClient | undefined,
  t: (key: string) => string,
): { text: string; retry: (() => void) | undefined } {
  const retry = known === undefined || answersLater(error) ? retryOf(client, error) : undefined;
  if (error instanceof Unreachable && retry) return { text: t('ui.error.unreachableRead'), retry };
  return { text: known ?? t('ui.error.unknown'), retry };
}

/** What a refusal says when the page knows no better words for it. */
function plainWords(t: (key: string) => string): Partial<Record<number, string>> {
  return {
    400: t('ui.error.badRequest'),
    403: t('ui.error.forbidden'),
    422: t('ui.error.invalid'),
    429: t('ui.error.tooSoon'),
  };
}

/** What a failed change says when nothing on the page does (a toast):
 * nothing when the person declined it. */
export function unsaidText(error: Error, t: (key: string) => string): string | undefined {
  if (error instanceof Declined) return undefined;
  return knownText(error, plainWords(t), t) ?? t('ui.error.unknown');
}

/** What a failed change says, for a page that shows it itself (a dialog's
 * error): that the server could not be reached or did not answer in time,
 * which doing it again may cure, else that something went wrong. */
export function failureText(error: Error, t: (key: string) => string): string {
  saysError(error);
  if (error instanceof Unreachable) return t('ui.error.unreachable');
  if (error.name === 'TimeoutError') return t('ui.error.timeout');
  return t('ui.error.unknown');
}

/** Whether the server may answer the call next time: it did not in time,
 * or could not be reached. */
function answersLater(error: Error): boolean {
  return error.name === 'TimeoutError' || error instanceof Unreachable;
}

/** A dialog's error prop for its failed change, none while it has not
 * failed. */
export function failedChange(error: Error | null, t: (key: string) => string): { error?: string } {
  return error ? { error: failureText(error, t) } : {};
}

/** The text for an error the page can name, else undefined. */
function knownText(
  error: Error,
  byStatus: Partial<Record<number, string>>,
  t: (key: string) => string,
): string | undefined {
  if (answersLater(error)) return failureText(error, t);
  if (error instanceof Explained) return t(error.key);
  if (error instanceof ProblemError) return byStatus[error.status];
  return undefined;
}

/** Runs again the reads that failed with this error, or undefined when
 * none did: a failed change is tried again by doing it again. */
function retryOf(client: QueryClient | undefined, error: Error) {
  const failed = (q: { state: { error: unknown } }) => q.state.error === error;
  if (!client?.getQueryCache().findAll({ predicate: failed }).length) return undefined;
  return () => void client.refetchQueries({ predicate: failed });
}
