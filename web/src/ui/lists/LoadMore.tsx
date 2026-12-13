// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Loading, PanelFooter } from '@data-insights-ai/ui';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

/** What a list that loads its next page needs of an infinite query. */
export interface Pages {
  hasNextPage: boolean;
  isFetchingNextPage: boolean;
  /** The last page asked for did not arrive. */
  isFetchNextPageError: boolean;
  fetchNextPage: () => Promise<unknown>;
}

/**
 * The end of a list that loads its next page by itself, as Slack's and
 * Mattermost's do, with no button: once the end comes within a screen of
 * view, by scrolling or by moving the focus to the last rows, the next
 * page loads, and a status line says so (read out politely; the region is
 * always there, so the words are heard). A page that did not arrive stops
 * the loading, so a failing server is not asked again and again, and says
 * so with "Try again". `label` says what loads.
 */
export function AutoLoad({ list, label }: { list: Pages; label?: string }) {
  const { t } = useTranslation();
  const end = useRef<HTMLDivElement>(null);
  const { hasNextPage, isFetchingNextPage, isFetchNextPageError, fetchNextPage } = list;
  const waiting = hasNextPage && !isFetchingNextPage && !isFetchNextPageError;
  useEffect(() => {
    const el = end.current;
    // Observed anew after each page: an end still in view loads the next.
    if (!el || !waiting || typeof IntersectionObserver === 'undefined') return;
    const seen = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) void fetchNextPage();
      },
      { rootMargin: '0px 0px 100% 0px' },
    );
    seen.observe(el);
    return () => {
      seen.disconnect();
    };
  }, [waiting, fetchNextPage]);
  const loading = label ?? t('lists.loadingMore');
  const failed = hasNextPage && isFetchNextPageError && !isFetchingNextPage;
  return (
    <div ref={end} className="auto-load">
      {isFetchingNextPage && (
        <span aria-hidden>
          <Loading shape="inline" delay={0} label={loading} />
        </span>
      )}
      <p role="status" className="visually-hidden">
        {isFetchingNextPage ? loading : ''}
      </p>
      {failed && (
        <p className="auto-load-failed" role="alert">
          {t('lists.failed')}{' '}
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              void fetchNextPage();
            }}
          >
            {t('lists.retry')}
          </Button>
        </p>
      )}
    </div>
  );
}

/** A list panel's footer: how many are shown, and the next page as the
 * end comes into view, so a list of a thousand loads a page at a time. */
export function LoadMore({ list, shown }: { list: Pages; shown: number }) {
  const { t } = useTranslation();
  if (shown === 0) return null;
  return (
    <>
      <PanelFooter>
        {t(list.hasNextPage ? 'schedule.more.shown' : 'schedule.more.all', { count: shown })}
      </PanelFooter>
      <AutoLoad list={list} />
    </>
  );
}
