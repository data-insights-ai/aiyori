// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeIcon,
  NoticeText,
  NoticeTitle,
  RouteBoundary,
  TechnicalDetails,
  Toolbar,
} from '@data-insights-ai/ui';
import { type ReactNode, Suspense, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { partFailed, reloadLatest } from '../worker/register';

/** Reports a part that failed: to the browser's console, the app's only
 * report of an error, and to the worker's side, which looks for a newer
 * release at once (partFailed). */
export function reportFailure(error: unknown): void {
  console.error(error);
  partFailed();
}

/**
 * Keeps the rest of the app usable when a page or a part fails while it
 * renders: data an old build does not expect from a newer server, a build
 * file that is gone. A part that fails shows PartFailure; a part whose code
 * still loads shows nothing in its place, never hiding the page around it;
 * a new `resetKey` tries a failed part again. The router puts the same
 * fallback around every page
 * (router.tsx); the shell, chat and settings put this around each part a
 * feature plugs in. A `quiet` part, too small to hold the fallback (a
 * count in a tab), shows nothing instead: the page it leads to says it.
 */
export function PartBoundary({
  resetKey,
  quiet = false,
  children,
}: {
  resetKey?: string;
  quiet?: boolean;
  children: ReactNode;
}) {
  const [error, setError] = useState<unknown>();
  return (
    <RouteBoundary
      {...(resetKey !== undefined && { resetKey })}
      fallback={quiet ? null : <PartFailure error={error} />}
      onError={(caught) => {
        setError(caught);
        reportFailure(caught);
      }}
    >
      {/* A part whose chunk preloadSlots did not get (offline, a release
          deployed in between) waits empty in its place; without this
          boundary it would suspend up to the router's, which hides the
          whole page until the chunk arrives. */}
      <Suspense fallback={null}>{children}</Suspense>
    </RouteBoundary>
  );
}

/** What stands in a failed part's place: that it failed, a Reload into the
 * current release (reloadLatest), and the error's message in technical
 * details, closed until asked for. */
export function PartFailure({ error }: { error: unknown }) {
  const { t } = useTranslation();
  const id = useId();
  const message = messageOf(error);
  return (
    <Notice tone="danger" className="part-failure">
      <NoticeIcon />
      <NoticeText>
        <NoticeTitle>{t('ui.failure.title')}</NoticeTitle>
        <NoticeBody>{t('ui.failure.body')}</NoticeBody>
        <TechnicalDetails
          id={id}
          title={t('ui.failure.detailsTitle')}
          toggleLabel={t('ui.failure.details')}
          copyLabel={(label) => t('ui.failure.copy', { label })}
          copiedLabel={t('ui.failure.copied')}
          values={[{ key: 'message', label: t('ui.failure.message'), value: message }]}
        />
      </NoticeText>
      <NoticeAction>
        <Toolbar>
          <Button variant="secondary" onClick={() => void reloadLatest()}>
            {t('ui.failure.reload')}
          </Button>
        </Toolbar>
      </NoticeAction>
    </Notice>
  );
}

/** The words of what was thrown: an Error's message, a thrown string. */
function messageOf(error: unknown): string {
  if (error instanceof Error) return error.message;
  return typeof error === 'string' ? error : '';
}
