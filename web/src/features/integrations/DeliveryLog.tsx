// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  EmptyState,
  Entry,
  EntryDetail,
  EntryEnd,
  EntryList,
  StatusPill,
} from '@data-insights-ai/ui';
import type { InfiniteData, UseInfiniteQueryResult } from '@tanstack/react-query';
import { Fragment, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { entryOf } from '../../i18n/i18n';

import { useTimeZone } from '../people';
import { useClock } from '../people/preferences';
import { zoned } from '../../ui/when';

import { ErrorText } from '../../ui/ErrorText';
import type { Delivery, DeliveryList } from './queries';
import { AutoLoad } from '../../ui/lists/LoadMore';

const tones = { delivered: 'ok', failed: 'danger', pending: 'warn', skipped: 'neutral' } as const;

/** A log, newest first, with older pages on demand: outgoing webhooks'
 * and slash commands' deliveries and meeting feeds' imports. */
export function PagedLog<T extends { id: string }>({
  label,
  log,
  empty,
  entry,
}: {
  label: string;
  log: UseInfiniteQueryResult<InfiniteData<{ items: T[] }>>;
  empty: { title: string; body: string };
  entry: (item: T) => ReactNode;
}) {
  const items = log.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <>
      <ErrorText error={log.error} />
      {log.isSuccess && items.length === 0 && <EmptyState {...empty} />}
      {items.length > 0 && (
        <EntryList label={label}>
          {items.map((item) => (
            <Fragment key={item.id}>{entry(item)}</Fragment>
          ))}
        </EntryList>
      )}
      <AutoLoad list={log} />
    </>
  );
}

/** A delivery log: each call's state, tries, answer and error. */
export function DeliveryLog({
  label,
  log,
}: {
  label: string;
  log: UseInfiniteQueryResult<InfiniteData<DeliveryList>>;
}) {
  const { t } = useTranslation();
  return (
    <PagedLog
      label={label}
      log={log}
      empty={{ title: t('integrations.log.none'), body: t('integrations.log.noneBody') }}
      entry={(d) => <DeliveryEntry delivery={d} />}
    />
  );
}

function DeliveryEntry({ delivery: d }: { delivery: Delivery }) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const clock = useClock();
  const when = (iso: string) =>
    new Date(iso).toLocaleString(regional(i18n.language), {
      ...zoned(zone),
      ...clock,
      dateStyle: 'short',
      timeStyle: 'medium',
    });
  const facts = [
    t('integrations.log.attempts', { count: d.attempts }),
    d.statusCode === undefined ? '' : t('integrations.log.statusCode', { code: d.statusCode }),
    // The server's error for an answer is "status 500", which the code says already.
    d.error === undefined || d.error === `status ${String(d.statusCode)}` ? '' : d.error,
    d.nextAttemptAt === undefined
      ? ''
      : t('integrations.log.next', { when: when(d.nextAttemptAt) }),
  ].filter((f) => f !== '');
  return (
    <Entry>
      <StatusPill tone={entryOf(tones, d.status) ?? 'neutral'}>
        {t(`integrations.status.${d.status}`)}
      </StatusPill>
      <EntryDetail>{facts.join(' · ')}</EntryDetail>
      <EntryEnd>
        <time dateTime={d.updatedAt}>{when(d.updatedAt)}</time>
      </EntryEnd>
    </Entry>
  );
}
