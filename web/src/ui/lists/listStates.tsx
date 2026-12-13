// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { EmptyState, EmptyStateIcon, Loading } from '@data-insights-ai/ui';
import { Children, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

/** A list's empty state: its title, one line and an optional icon. */
export interface Empty {
  title: string;
  body: string;
  icon?: ReactNode;
}

/**
 * What a list shows besides its rows: what went wrong, a loading line
 * while it loads, its empty state when it has none. Every list renders
 * them inside its own surface, where its rows go (a `Collection`'s card,
 * an `ItemList`'s list), never beside it: an empty list looks like the
 * same list without rows.
 */
export function ListStates({
  pending = false,
  error,
  empty = false,
}: {
  pending?: boolean | undefined;
  /** What went wrong (an ErrorText), shown above the rest. */
  error?: ReactNode;
  /** The empty state, or false while there are rows. */
  empty?: Empty | ReactNode | false | undefined;
}) {
  const { t } = useTranslation();
  return (
    <>
      {error}
      {pending && <Loading label={t('ui.loading')} />}
      {Boolean(empty) && <EmptyOf empty={empty} />}
    </>
  );
}

function EmptyOf({ empty }: { empty: Empty | ReactNode }) {
  if (!isEmpty(empty)) return empty;
  return (
    <EmptyState title={empty.title} body={empty.body}>
      {empty.icon !== undefined && <EmptyStateIcon>{empty.icon}</EmptyStateIcon>}
    </EmptyState>
  );
}

const isEmpty = (value: unknown): value is Empty =>
  typeof value === 'object' && value !== null && 'title' in value && 'body' in value;

/**
 * A list of `item-row`s on one surface (inbox, threads, channels): the
 * states of `ListStates` and the rows in the same frame, which a phone
 * draws edge to edge.
 */
export function ItemList({
  label,
  pending,
  error,
  empty,
  children,
}: {
  label: string;
  pending?: boolean | undefined;
  error?: ReactNode;
  empty?: Empty | ReactNode | false | undefined;
  /** The rows, `li.item-row`s. */
  children?: ReactNode;
}) {
  return (
    <div className="item-surface">
      <ListStates pending={pending} error={error} empty={empty} />
      {/* Hidden, not removed, while it has no rows: a refetch keeps the
          same list, and assistive technology hears of no empty one. */}
      <ul className="item-list" aria-label={label} hidden={Children.count(children) === 0}>
        {children}
      </ul>
    </div>
  );
}
