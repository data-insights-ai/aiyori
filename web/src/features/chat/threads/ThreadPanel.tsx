// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Loading } from '@data-insights-ai/ui';
import { useQueryClient } from '@tanstack/react-query';
import { ArrowLeft, X } from 'lucide-react';
import { type ReactNode, type RefObject, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { useThreadReadUpTo } from './followedThreads';
import { Composer } from '../composer';
import { composerPlace, FollowButton, replyRequested } from '../actions';
import { MessageList, useMessageTarget } from '../messages';
import { type Channel, type Message, useMessage } from '..';
import { ReaderNote, voiceIn } from '../channels';
import { openNewestReplies, openRepliesAt, useReplies } from './threadQueries';
import '../chat.css';

/**
 * A thread beside its channel: the first message and its replies oldest
 * first in one scroll, and a composer that may send the reply to the channel too. On a
 * narrow screen it takes the channel's place. Focus moves to its heading
 * when it opens, or to its reply field when a reply opened it. Showing the newest reply marks the thread read; its head
 * follows or unfollows it.
 */
export function ThreadPanel({
  channel,
  channelTitle,
  backTo = channelTitle,
  rootId,
  me,
  target,
  actions,
  onClose,
}: {
  channel: Channel;
  channelTitle: string;
  /** What closing it returns to on a phone, when not the channel. */
  backTo?: string | undefined;
  rootId: string;
  me: string;
  /** A reply to bring into view and highlight (`?message=`, a permalink). */
  target?: string | undefined;
  /** More of the head's buttons, before Follow: the thread's width. */
  actions?: ReactNode;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const root = useMessage(rootId);
  const heading = useRef<HTMLHeadingElement>(null);
  // Its reply field takes the focus instead when a reply opened it.
  useEffect(() => {
    if (!replyRequested(rootId)) heading.current?.focus();
  }, [rootId]);

  return (
    <section id="thread-pane" className="chat-pane chat-thread" aria-labelledby="thread-title">
      <ThreadHead
        heading={heading}
        channelTitle={channelTitle}
        backTo={backTo}
        root={root.data}
        actions={actions}
        onClose={onClose}
      />
      <ErrorText error={root.error} inset="surface" />
      {root.isPending && <Loading label={t('ui.loading')} inset="surface" />}
      <ThreadReplies
        channelId={channel.id}
        root={root.data}
        rootId={rootId}
        me={me}
        target={target}
      />
      {channel.role !== undefined &&
        !channel.archived &&
        !channel.deactivated &&
        root.data &&
        !root.data.deleted &&
        (voiceIn(channel).reply ? (
          <Composer
            key={rootId}
            channelId={channel.id}
            place={t('chat.thread.place')}
            thread={{ rootId, channelTitle, alsoInChannel: voiceIn(channel).post }}
          />
        ) : (
          <ReaderNote channel={channel} thread />
        ))}
    </section>
  );
}

/** A thread's first message and its replies in one scroll, paged both
 * ways; the first message heads the feed once no older reply is left to
 * load, as in Slack; a permalink to a reply further
 * back than the newest page opens the pages around it (`openRepliesAt`). */
function ThreadReplies({
  channelId,
  root,
  rootId,
  me,
  target,
}: {
  channelId: string;
  root: Message | undefined;
  rootId: string;
  me: string;
  target: string | undefined;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const replies = useReplies(rootId);
  const items = replies.data?.pages.flatMap((p) => p.items).reverse() ?? [];
  useThreadReadUpTo(channelId, rootId, items);
  const list = {
    belongs: (m: Message) => m.threadRootId === rootId,
    open: (id: string) => openRepliesAt(queryClient, rootId, id),
  };
  const jump = useMessageTarget(list, target, items, (replies.data?.pages.length ?? 0) > 0);
  return (
    <>
      <ErrorText error={replies.error} />
      <MessageList
        label={t('chat.thread.repliesLabel')}
        items={items}
        lead={
          root && {
            message: root,
            divider: t('chat.thread.replies', { count: root.replyCount }),
          }
        }
        me={me}
        target={jump === 'lost' ? undefined : target}
        busy={jump === 'seeking'}
        composer={composerPlace(channelId, rootId)}
        older={{
          has: replies.hasNextPage,
          loading: replies.isFetchingNextPage,
          failed: replies.isFetchNextPageError,
          load: () => void replies.fetchNextPage(),
        }}
        newer={{
          has: replies.hasPreviousPage,
          loading: replies.isFetchingPreviousPage,
          failed: replies.isFetchPreviousPageError,
          load: () => void replies.fetchPreviousPage(),
          toNewest: () => void openNewestReplies(queryClient, rootId),
        }}
      />
    </>
  );
}

/** The thread's head: on a phone a back arrow to the channel, its
 * heading and channel, then its buttons. */
function ThreadHead({
  heading,
  channelTitle,
  backTo,
  root,
  actions,
  onClose,
}: {
  heading: RefObject<HTMLHeadingElement | null>;
  channelTitle: string;
  backTo: string;
  root: Message | undefined;
  actions: ReactNode;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <header className="chat-head">
      {/* On a phone the thread fills the screen as the channel does: its
          back arrow returns there, in place of the close button. */}
      <Button
        variant="ghost"
        size="sm"
        iconOnly
        className="chat-back"
        aria-label={t('chat.thread.back', { name: backTo })}
        title={t('chat.thread.back', { name: backTo })}
        onClick={onClose}
      >
        <ArrowLeft aria-hidden />
      </Button>
      <div className="chat-head-text">
        <h2 id="thread-title" className="chat-title" ref={heading} tabIndex={-1}>
          {t('chat.thread.title')}
        </h2>
        <p className="chat-topic">{channelTitle}</p>
      </div>
      {actions}
      {root && <FollowButton root={root} />}
      <Button
        variant="ghost"
        size="sm"
        iconOnly
        className="thread-close"
        aria-label={t('chat.thread.close')}
        title={t('chat.thread.close')}
        onClick={onClose}
      >
        <X aria-hidden />
      </Button>
    </header>
  );
}
