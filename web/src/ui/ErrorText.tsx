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

import { Declined, Explained, ProblemError } from '../api/problem';

/** What went wrong, in words a person can act on; announced to screen readers (a danger Notice is an alert). A page
 * passes `rejected`, `invalid`, `conflict`, `forbidden` and `limited` when it knows what a request not
 * accepted (400, such as a passkey or an invitation), a rejected entry (422), a clash (409), a refusal (403) or a limit
 * reached (429) means for it; otherwise one that comes too soon says to wait, and one the server did not answer in time says so. An error the page cannot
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
  const byStatus: Partial<Record<number, string>> = {
    400: rejected ?? t('ui.error.badRequest'),
    403: forbidden ?? t('ui.error.forbidden'),
    422: invalid ?? t('ui.error.invalid'),
    409: conflict,
    429: limited ?? t('ui.error.tooSoon'),
  };
  // A server that did not answer in time (src/api/client.ts) may answer
  // the next time: a read offers to try again.
  const late = error.name === 'TimeoutError';
  const text = late ? t('ui.error.timeout') : knownText(error, byStatus, t);
  const retry = text === undefined || late ? retryOf(client, error) : undefined;
  const requestId = error instanceof ProblemError ? error.requestId : undefined;
  return (
    <Notice variant="line" tone="danger" {...(inset ? { inset } : {})}>
      <NoticeTitle>{text ?? t('ui.error.unknown')}</NoticeTitle>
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

/** The text for an error the page can name, else undefined. */
function knownText(
  error: Error,
  byStatus: Partial<Record<number, string>>,
  t: (key: string) => string,
): string | undefined {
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
