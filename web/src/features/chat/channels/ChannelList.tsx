// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, EmptyState, EmptyStateIcon, StatusPill } from '@data-insights-ai/ui';
import { Link, useNavigate } from '@tanstack/react-router';
import { Hash, Lock, SearchX } from 'lucide-react';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { ErrorText } from '../../../ui/ErrorText';
import { AutoLoad } from '../../../ui/lists/LoadMore';
import {
  type DirectoryShow,
  type DirectorySort,
  type DirectoryType,
  useChannelDirectory,
} from './channelDirectory';
import { ItemList } from '../../../ui/lists/listStates';
import { type Channel } from '..';
import { useJoinChannel } from './conversationMutations';
import '../chat.css';
import './channels.css';

/** The channels to browse (the public ones and the caller's private ones)
 * matching `text`, of `type` and `show`, in `sort`'s order, as
 * Mattermost's "Browse channels" lists them: a row each, which as a whole
 * opens the channel (a visitor may read a public one, an archived one
 * opens read-only), with a lock for a private one, its name, its purpose
 * in the body font, how many are in it, and at its end Private, Archived,
 * Joined or Join; the next page as the end comes into view. */
export function ChannelList({
  text,
  sort,
  type,
  show,
}: {
  text: string;
  sort: DirectorySort;
  type: DirectoryType;
  show: DirectoryShow;
}) {
  const { t } = useTranslation();
  const list = useChannelDirectory(text, sort, true, { type, show });
  const join = useJoinChannel();
  const navigate = useNavigate();
  const joinAndOpen = (c: Channel) => {
    join.mutate(c.id, {
      onSuccess: (joined) => {
        void navigate({ to: '/channels/$channelId', params: { channelId: joined.id } });
      },
    });
  };
  return (
    <>
      {/* Kept while a filter refetches, so the list stays where it was. */}
      <ItemList
        label={t('chat.channels.listTitle')}
        pending={list.isPending}
        error={<ErrorText error={join.error ?? list.error} />}
        empty={
          list.isSuccess &&
          list.items.length === 0 && (
            <NoChannels searched={list.searched} filtered={type !== 'all' || show !== 'all'} />
          )
        }
      >
        {list.items.map((c) => (
          <ChannelRow key={c.id} channel={c} busy={join.isPending} onJoin={joinAndOpen} />
        ))}
      </ItemList>
      <AutoLoad list={list} />
    </>
  );
}

function NoChannels({ searched, filtered }: { searched: string; filtered: boolean }) {
  const { t } = useTranslation();
  if (searched !== '')
    return (
      <EmptyState title={t('chat.channels.noMatch', { q: searched })} body={t('search.noneHint')}>
        <EmptyStateIcon>
          <SearchX />
        </EmptyStateIcon>
      </EmptyState>
    );
  if (filtered)
    return (
      <EmptyState title={t('chat.channels.noneFiltered')} body={t('search.noneHint')}>
        <EmptyStateIcon>
          <SearchX />
        </EmptyStateIcon>
      </EmptyState>
    );
  return (
    <EmptyState title={t('chat.channels.noneTitle')} body={t('chat.channels.noneBody')}>
      <EmptyStateIcon>
        <Hash />
      </EmptyStateIcon>
    </EmptyState>
  );
}

function ChannelRow({
  channel: c,
  busy,
  onJoin,
}: {
  channel: Channel;
  busy: boolean;
  onJoin: (c: Channel) => void;
}) {
  const { t, i18n } = useTranslation();
  const id = useId();
  const purpose = c.description || c.topic;
  const members = t('chat.channels.memberCount', {
    count: c.memberCount ?? 0,
    formatted: new Intl.NumberFormat(regional(i18n.language)).format(c.memberCount ?? 0),
  });
  return (
    <li className="item-row">
      <span className="item-row-icon" aria-hidden>
        {c.kind === 'private' ? <Lock /> : <Hash />}
      </span>
      <div className="item-row-main">
        {/* The link holds the name alone, so its name is all it shows
            (WCAG 2.5.3), and covers the row; private, the purpose and the
            count describe it. */}
        <Link
          to="/channels/$channelId"
          params={{ channelId: c.id }}
          className="item-row-title item-row-link"
          aria-describedby={`${id}-about`}
        >
          <span className="visually-hidden">#</span>
          {c.name}
        </Link>
        {/* One line under the name: the lock already shows "private", which
            only a screen reader hears, as the icon is hidden from it. */}
        <span id={`${id}-about`} className="item-row-text item-row-meta">
          {c.kind === 'private' && (
            <span className="visually-hidden">{t('chat.channels.private')}, </span>
          )}
          {members}
          {purpose && ` · ${purpose}`}
        </span>
      </div>
      {c.archived ? (
        <StatusPill tone="warn">{t('chat.channels.archived')}</StatusPill>
      ) : c.role ? (
        <StatusPill tone="ok">{t('chat.channels.joined')}</StatusPill>
      ) : (
        <Button
          variant="secondary"
          size="sm"
          disabled={busy}
          // The visible word, and which channel: one button per row.
          aria-label={t('chat.channels.joinName', { name: c.name })}
          onClick={() => {
            onJoin(c);
          }}
        >
          {t('chat.channels.join')}
        </Button>
      )}
    </li>
  );
}
