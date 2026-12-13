// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  CellStack,
  InfiniteTable,
  type InfiniteRowPlace,
  StatusPill,
  TableCell,
  TableColumn,
  TableEmpty,
  TableHead,
  TableRow,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { useTimeZone } from '../people';
import { useClock } from '../people/preferences';
import type { Pages } from '../../ui/lists/LoadMore';
import { zoned } from '../../ui/when';

import type { AuditEvent } from './queries';
import { useIsRemoved, usePersonLookup } from '../people/directory';

/** Audit entries, newest first: when, what, who, on what, how it ended,
 * from where; read by scrolling, a page at a time (InfiniteTable, which
 * stops at a page that did not arrive and offers to try again). */
export function AuditTable({ events, list }: { events: AuditEvent[]; list: Pages }) {
  const removed = useIsRemoved();
  const lookup = usePersonLookup();
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const time = new Intl.DateTimeFormat(i18n.language, {
    ...zoned(zone),
    dateStyle: 'medium',
    timeStyle: 'medium',
    ...useClock(),
  });
  const actor = (e: AuditEvent) => {
    // Names come from the directory by id, disabled accounts too; a
    // deleted one no longer resolves and the lookup marks it removed.
    if (e.actor)
      return (
        lookup(e.actor)?.displayName ?? (removed(e.actor) ? t('audit.removedAccount') : e.actor)
      );
    return e.details.by === 'operator' ? t('audit.operator') : t('audit.unknown');
  };
  return (
    <InfiniteTable
      caption={t('audit.caption')}
      narrow="stack"
      count={events.length}
      rowKey={(i) => events[i]?.id ?? String(i)}
      renderRow={(i, { key, ...place }) => {
        const e = events[i];
        // React takes a key only as its own attribute, never spread.
        return (
          e && (
            <AuditRow
              key={key}
              {...place}
              event={e}
              when={time.format(new Date(e.at))}
              who={actor(e)}
            />
          )
        );
      }}
      hasMore={list.hasNextPage}
      loadingMore={list.isFetchingNextPage}
      onLoadMore={() => {
        void list.fetchNextPage();
      }}
      newEntriesLabel={(held) => t('audit.newEntries', { count: held })}
      footerLabel={(shown, more) => t(more ? 'audit.shown' : 'audit.all', { count: shown })}
      loadingLabel={t('lists.loadingMore')}
      retryLabel={t('lists.retry')}
    >
      <TableHead>
        <TableColumn>{t('audit.when')}</TableColumn>
        <TableColumn rowHeader>{t('audit.action')}</TableColumn>
        <TableColumn>{t('audit.actor')}</TableColumn>
        <TableColumn>{t('audit.target')}</TableColumn>
        <TableColumn>{t('audit.outcome')}</TableColumn>
        <TableColumn>{t('audit.address')}</TableColumn>
      </TableHead>
      <TableEmpty message={t('audit.none')} />
    </InfiniteTable>
  );
}

/** One entry, with its place in the table spread onto the row. */
function AuditRow({
  event: e,
  when,
  who,
  ...place
}: Omit<InfiniteRowPlace, 'key'> & { event: AuditEvent; when: string; who: string }) {
  const { t } = useTranslation();
  return (
    <TableRow {...place}>
      <TableCell mono>{when}</TableCell>
      <TableCell>
        <CellStack
          primary={t(`audit.actions.${e.action}`)}
          secondary={Object.entries(e.details).map(([k, v]) => `${k}: ${v}`)}
        />
      </TableCell>
      <TableCell label={t('audit.actor')}>
        <CellStack primary={who} {...(e.keyId ? { secondary: t('audit.viaKey') } : {})} />
      </TableCell>
      <TableCell mono label={t('audit.target')}>
        {e.target}
      </TableCell>
      <TableCell label={t('audit.outcome')}>
        <StatusPill tone={e.outcome === 'success' ? 'ok' : 'warn'}>
          {t(`audit.outcomes.${e.outcome}`)}
        </StatusPill>
      </TableCell>
      <TableCell mono label={t('audit.address')}>
        {e.ip ?? '–'}
      </TableCell>
    </TableRow>
  );
}
