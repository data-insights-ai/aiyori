// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Badge, Button, Menu, MenuItem, Page } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { CheckCheck, ListFilter, MessagesSquare, Ellipsis } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { usePageTitle } from '../../../app/pageTitle';
import { ConversationTopics } from '../../../realtime/useTopic';
import { AutoLoad } from '../../../ui/lists/LoadMore';
import { ListPageHeader } from '../../../ui/page/TopBar';
import { useServerText, useTitle, useChannel } from '..';
import { useSetFollowing } from '../actions';
import { useExcerpt } from '../markdown';
import { shownAuthor, shownText } from '../messages/author';
import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { avatarOf, usePeople } from '../../people/directory';
import { useShortWhen } from '../../people/preferences';
import { Avatar } from '../../people/profile';
import {
  type FollowedThread,
  useMarkAllThreadsRead,
  useMyThreads,
  useUnreadThreads,
} from './followedThreads';
import { ItemList } from '../../../ui/lists/listStates';
import { useSwipeAction } from './swipeAction';
import '../chat.css';
import './threads.css';

/** The threads the caller follows, newest reply first, those with new
 * replies counted; a filter button in the header, as Apple Mail's, shows
 * only those (Mattermost's Unread tab), and one beside it marks them all
 * read. Each row opens the thread beside
 * its channel; its menu, or a swipe on a phone, unfollows it. */
export function ThreadsPage() {
  const { t } = useTranslation();
  const [unread, setUnread] = useState(false);
  usePageTitle(t('threads.title'));
  const filter = (
    <>
      <MarkAllRead />
      <UnreadFilter on={unread} onChange={setUnread} />
    </>
  );
  return (
    <Page width="list">
      <ListPageHeader
        title={t('threads.title')}
        lede={t('threads.intro')}
        actions={filter}
        back={<Link to="/" />}
        backLabel={t('navigation.chats')}
      />
      <p className="list-filter-note" role="status">
        {unread ? t('threads.filteredUnread') : ''}
      </p>
      <ThreadList unread={unread} />
    </Page>
  );
}

/** The filter, as Apple Mail's: pressed, only the threads with new replies. */
function UnreadFilter({ on, onChange }: { on: boolean; onChange: (on: boolean) => void }) {
  const { t } = useTranslation();
  return (
    <Button
      variant={on ? 'secondary' : 'ghost'}
      iconOnly
      aria-pressed={on}
      aria-label={t('threads.unreadOnly')}
      title={t('threads.unreadOnly')}
      onClick={() => {
        onChange(!on);
      }}
    >
      <ListFilter aria-hidden />
    </Button>
  );
}

/** Marks every followed thread read (markAllThreadsRead), while one has
 * new replies. */
function MarkAllRead() {
  const { t } = useTranslation();
  const unread = useUnreadThreads();
  const mark = useMarkAllThreadsRead();
  if (unread === 0 && !mark.error) return null;
  return (
    <>
      <Button
        variant="ghost"
        iconOnly
        loading={mark.isPending}
        aria-label={t('threads.markAllRead')}
        title={t('threads.markAllRead')}
        onClick={() => {
          mark.mutate();
        }}
      >
        <CheckCheck aria-hidden />
      </Button>
      <ErrorText error={mark.error} />
    </>
  );
}

function ThreadList({ unread }: { unread: boolean }) {
  const { t } = useTranslation();
  const threads = useMyThreads(unread);
  const items = threads.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <>
      <ConversationTopics ids={items.map((thread) => thread.root.channelId)} />
      <ItemList
        label={t(unread ? 'threads.unreadTitle' : 'threads.listTitle')}
        pending={threads.isPending}
        error={<ErrorText error={threads.error} />}
        empty={
          threads.isSuccess &&
          items.length === 0 && {
            title: t(unread ? 'threads.emptyUnread' : 'threads.empty'),
            body: t(unread ? 'threads.emptyUnreadBody' : 'threads.emptyBody'),
            icon: <MessagesSquare />,
          }
        }
      >
        {items.map((thread) => (
          <ThreadRow key={thread.root.id} thread={thread} />
        ))}
      </ItemList>
      <AutoLoad list={threads} />
    </>
  );
}

/** One thread: who started it and where, the start of its text in the
 * body font, when it last had a reply, how many are new, and its menu.
 * The page follows its channel, whose events keep it current. */
function ThreadRow({ thread }: { thread: FollowedThread }) {
  const { t } = useTranslation();
  const me = useMe().data?.id ?? '';
  const people = usePeople();
  const excerpt = useExcerpt();
  const title = useTitle();
  const when = useShortWhen();
  const { root } = thread;
  const channel = useChannel(root.channelId);
  const said = useServerText(root.channelId, shownText(root));
  const unfollow = useSetFollowing();
  const author = people(shownAuthor(root));
  const where = channel.data ? title(channel.data, me) : '';
  // A direct conversation's title is the other person's name: "Rene in
  // Rene" would read like a channel.
  const heading =
    channel.data?.kind === 'direct'
      ? t('threads.rowDirect', { name: author.displayName })
      : t('threads.row', { name: author.displayName, channel: where });
  const text = root.deleted ? t('chat.message.deleted') : excerpt(said, 140);
  const at = root.lastReplyAt ?? root.createdAt;
  const leave = () => {
    unfollow.mutate({ message: root, follow: false });
  };
  const swipe = useSwipeAction();
  return (
    <li className="item-row thread-row" {...swipe.row}>
      <span className="item-row-icon">
        <Avatar {...avatarOf(author)} size={32} />
      </span>
      <Link
        to="/channels/$channelId"
        params={{ channelId: root.channelId }}
        search={{ thread: root.id }}
        className="item-row-main"
      >
        <span className="item-row-title">{heading}</span>
        <span className="item-row-text">{text}</span>
      </Link>
      <span className="item-row-end">
        <time className="item-row-meta" dateTime={at}>
          {when(at)}
        </time>
        {thread.unreadCount > 0 && (
          <Badge tone="alert" track="prose">
            <span aria-hidden>{thread.unreadCount}</span>
            <span className="visually-hidden">
              {t('threads.new', { count: thread.unreadCount })}
            </span>
          </Badge>
        )}
      </span>
      {swipe.shown ? (
        <Button variant="danger" size="sm" className="item-row-swiped" onClick={leave}>
          {t('chat.thread.unfollow')}
        </Button>
      ) : (
        <ThreadMenu heading={heading} onUnfollow={leave} />
      )}
    </li>
  );
}

/** The row's menu: unfollow, named for its thread. */
function ThreadMenu({ heading, onUnfollow }: { heading: string; onUnfollow: () => void }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <Menu
      open={open}
      onOpenChange={setOpen}
      label={t('threads.menu', { thread: heading })}
      trigger={(props) => (
        <Button
          {...props}
          variant="ghost"
          size="sm"
          iconOnly
          aria-label={t('threads.menu', { thread: heading })}
          title={t('threads.menuShort')}
        >
          <Ellipsis aria-hidden />
        </Button>
      )}
    >
      <MenuItem
        onSelect={() => {
          setOpen(false);
          onUnfollow();
        }}
      >
        {t('chat.thread.unfollow')}
      </MenuItem>
    </Menu>
  );
}
