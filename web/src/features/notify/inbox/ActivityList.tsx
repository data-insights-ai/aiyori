// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, EmptyState, EmptyStateIcon } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import {
  AlarmClock,
  AtSign,
  Bot,
  Check,
  CheckCheck,
  Hash,
  ListChecks,
  MessageCircle,
  MessagesSquare,
  SmilePlus,
  Users,
  Vote,
} from 'lucide-react';
import { type ReactNode, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { entryOf } from '../../../i18n/i18n';

import { ErrorText } from '../../../ui/ErrorText';
import { useInbox } from '..';
import { useShortWhen } from '../../people/preferences';
import { AutoLoad } from '../../../ui/lists/LoadMore';
import { ItemList } from '../../../ui/lists/listStates';
import { type Item, type Kind, useInboxItems, useItemReads, useMarkDone } from './inboxItems';

const icons: Record<Kind, ReactNode> = {
  mention: <AtSign />,
  direct: <MessageCircle />,
  thread: <MessagesSquare />,
  reminder: <AlarmClock />,
  agent: <Bot />,
  actionItem: <ListChecks />,
  poll: <Vote />,
  channel: <Hash />,
  membership: <Users />,
  reaction: <SmilePlus />,
};

/** Activity as the page and the bell's panel show it: its items, newest
 * first, and marking them done. Both read the same query, so the bell's
 * count, its panel and the page never differ. */
export function useActivityItems(me: string) {
  const inbox = useInbox();
  const reads = useItemReads();
  const itemsOf = useInboxItems(me);
  const done = useMarkDone();
  // Whether the caught-up line takes the focus when it shows: the list,
  // and the button or item that had the focus, went with the last done.
  const [cleared, setCleared] = useState(false);
  return {
    items: inbox.data ? itemsOf(inbox.data) : [],
    pending: inbox.isPending || reads.pending,
    // Unread threads on a further page are waiting too.
    loaded: inbox.isSuccess && !reads.pending && !reads.error && !reads.threads.hasNextPage,
    threads: reads.threads,
    marking: done.isPending,
    // A failed read is the list's error too: the query has no data then,
    // so waiting for data alone would never end.
    error: done.error ?? inbox.error ?? reads.error,
    cleared,
    /** "Mark all done": the items shown. */
    markAll: (items: Item[]) => {
      setCleared(true);
      done.mutate(items);
    },
    /** A reaction is done once its message is opened: unlike the others it
     * asks for nothing, and reading the conversation leaves it. */
    opened: (item: Item) => {
      if (item.kind === 'reaction') done.mutate([item]);
    },
    /** One item's done, its row's neighbour taking the focus. */
    markOne: (item: Item, row: HTMLElement) => {
      setCleared(!moveFocusPast(row));
      done.mutate([item]);
    },
  };
}

type Activity = ReturnType<typeof useActivityItems>;

/** Before an item goes, its neighbour takes the focus (the next, else the
 * one before), so the focus is not lost with it; false when it was the
 * last (WCAG 2.4.3). */
function moveFocusPast(row: HTMLElement): boolean {
  const next = row.nextElementSibling ?? row.previousElementSibling;
  const link = next?.querySelector<HTMLElement>('a');
  link?.focus();
  return link !== undefined && link !== null;
}

/**
 * Activity's rows: each says what and where, opens its place, and is
 * marked done on the spot (its notification read, or its conversation or
 * thread read). `onOpen` runs when a row opens, as the bell closes its
 * panel. Empty, the list says the person is caught up.
 */
export function ActivityList({
  activity,
  items,
  onOpen,
}: {
  activity: Activity;
  items: Item[];
  onOpen?: () => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <ItemList
        label={t('inbox.listLabel')}
        pending={activity.pending}
        error={<ErrorText error={activity.error} />}
        empty={activity.loaded && items.length === 0 && <CaughtUp focus={activity.cleared} />}
      >
        {items.map((item) => (
          <ActivityRow
            key={`${item.kind}-${item.key}`}
            item={item}
            onOpen={() => {
              activity.opened(item);
              onOpen?.();
            }}
            onDone={(row) => {
              activity.markOne(item, row);
            }}
          />
        ))}
      </ItemList>
      <AutoLoad list={activity.threads} />
    </>
  );
}

/** "Mark all done" for the items shown. */
export function MarkAllDone({
  activity,
  items,
  variant,
}: {
  activity: Activity;
  items: Item[];
  variant: 'secondary' | 'ghost';
}) {
  const { t } = useTranslation();
  return (
    <Button
      variant={variant}
      size="sm"
      loading={activity.marking}
      onClick={() => {
        activity.markAll(items);
      }}
    >
      <CheckCheck aria-hidden />
      {t('inbox.allDone')}
    </Button>
  );
}

/** Nothing waits: the empty state says so, as every empty list does,
 * without the filters. It takes the focus when it replaces what had it. */
function CaughtUp({ focus }: { focus: boolean }) {
  const { t } = useTranslation();
  const line = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (focus) line.current?.focus();
  }, [focus]);
  return (
    <div ref={line} tabIndex={-1} className="inbox-caught-up">
      <EmptyState title={t('inbox.caughtUp')} body={t('inbox.caughtUpBody')}>
        <EmptyStateIcon>
          <CheckCheck />
        </EmptyStateIcon>
      </EmptyState>
    </div>
  );
}

function ActivityRow({
  item,
  onOpen,
  onDone,
}: {
  item: Item;
  onOpen: () => void;
  onDone: (row: HTMLElement) => void;
}) {
  const { t } = useTranslation();
  const when = useShortWhen();
  return (
    <li className={`item-row is-${item.kind}`}>
      <span className="item-row-icon" aria-hidden>
        {entryOf(icons, item.kind) ?? null}
      </span>
      <Link {...item.place} className="item-row-main" onClick={onOpen}>
        <span className="item-row-title">
          <span className="visually-hidden">{t(`inbox.kinds.${item.kind}`)}: </span>
          {item.title}
        </span>
        <span className="item-row-meta">
          {item.where ? `${item.where} · ` : ''}
          <time dateTime={item.at}>{when(item.at)}</time>
          {item.count !== undefined && (
            <span className="item-row-count">
              {' · '}
              {t('inbox.newCount', { count: item.count })}
            </span>
          )}
        </span>
      </Link>
      <Button
        variant="ghost"
        size="sm"
        iconOnly
        aria-label={t('inbox.done', { title: item.title })}
        title={t('inbox.doneShort')}
        onClick={(event) => {
          const row = event.currentTarget.closest('li');
          if (row) onDone(row);
        }}
      >
        <Check aria-hidden />
      </Button>
    </li>
  );
}
