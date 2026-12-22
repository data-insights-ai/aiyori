// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeTitle, useShortcut } from '@data-insights-ai/ui';
import { type CSSProperties, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import { usePageTitle } from '../../../app/pageTitle';
import { useTopic } from '../../../realtime/useTopic';
import { useThreadOverChannel } from '../../../ui/media';
import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { isMissing } from '../../../ui/page/missing';
import { ChannelHeader } from './ChannelHeader';
import { Composer } from '../composer';
import { ChannelFeed } from './ChannelFeed';
import { GuestsNotice } from './GuestsNotice';
import { ThreadResizer, ThreadWidthMenu, useThreadWidth } from './ThreadResizer';
import { ChannelNotices, useTitle, type Channel, type Message, useChannel, useMessages } from '..';
import { MissingChannel, ReaderNote, useJoinChannel, voiceIn } from '../channels';
import { readMark, ThreadPanel, useMarkRead } from '../threads';
import { typingEvent, useAttended } from '../presence';
import { useNewMessagesLine } from '../messages';
import { useNames } from '../../people/directory';
import '../chat.css';

/**
 * One conversation: its header, its messages with a "new messages" line
 * where the reader left off, its composer, and the thread `thread` names
 * beside it, as wide as the reader dragged it on this device (ThreadResizer).
 * Opening and closing a thread changes the URL, so a thread can
 * be linked and the back button closes it. `target` is a message to jump
 * to (`?message=`), from search, the inbox or a permalink: in the channel
 * when it is the open thread's root or no thread is open, else a reply
 * in the thread.
 */
export function ChannelPage({
  channelId,
  thread,
  target,
  onThread,
}: {
  channelId: string;
  thread: string | undefined;
  target?: string | undefined;
  onThread: (rootId: string | undefined) => void;
}) {
  const me = useMe().data?.id ?? '';
  const aim = targets(thread, target);
  const title = useTitle();
  const channel = useChannel(channelId);
  const messages = useMessages(channelId);
  const items = messages.data?.pages.flatMap((p) => p.items).reverse() ?? [];
  const name = channel.data ? title(channel.data, me) : '';
  const frame = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useThreadWidth();
  const covered = useCoveredByThread(thread);
  // The page shown also hears who types in it.
  useTopic(`channel:${channelId}`, typingEvent);
  usePageTitle(name);
  useReadUpTo(channel.data, items);
  const line = useNewMessagesLine(
    channelId,
    channel.data,
    { items, fromOldest: messages.isSuccess && !messages.hasNextPage },
    me,
  );

  if (isMissing(channel.error)) return <MissingChannel />;
  return (
    <div
      ref={frame}
      className={thread ? 'chat has-thread' : 'chat'}
      style={{ '--thread-width': `${String(width)}px` } as CSSProperties}
    >
      <section className="chat-pane chat-main" aria-label={name} inert={covered}>
        {channel.data && <ChannelHeader channel={channel.data} title={name} me={me} />}
        <ErrorText error={channel.error ?? messages.error} inset="surface" />
        <PageNotices channelId={channelId} channel={channel.data} me={me} />
        <ChannelFeed
          channelId={channelId}
          messages={messages}
          items={items}
          view={{
            me,
            target: aim.channel,
            line,
            onThread,
            headed: channel.data !== undefined,
            name,
          }}
        />
        {channel.data && <Footer channel={channel.data} place={name} />}
      </section>
      {thread && channel.data && (
        <>
          <ThreadResizer frame={frame} width={width} onWidth={setWidth} controls="thread-pane" />
          <ThreadPanel
            channel={channel.data}
            channelTitle={name}
            rootId={thread}
            me={me}
            target={aim.thread}
            actions={<ThreadWidthMenu frame={frame} width={width} onWidth={setWidth} />}
            onClose={() => {
              onThread(undefined);
              returnToRoot(frame.current, thread);
            }}
          />
        </>
      )}
    </div>
  );
}

/** What the conversation tells before its messages: that it is archived,
 * that guests read it, and the other features' notices (slot
 * channelNotices). */
function PageNotices({
  channelId,
  channel,
  me,
}: {
  channelId: string;
  channel: Channel | undefined;
  me: string;
}) {
  return (
    <>
      {channel?.archived && <ArchivedNotice />}
      <GuestsNotice channelId={channelId} me={me} />
      {channel && <ChannelNotices channel={channel} />}
    </>
  );
}

/** A notice that the channel is archived: it is read only. */
function ArchivedNotice() {
  const { t } = useTranslation();
  return (
    <Notice variant="line" tone="warn" inset="surface">
      <NoticeTitle>{t('chat.channel.archivedHint')}</NoticeTitle>
    </Notice>
  );
}

/** Whether the thread lies over the channel, in a window too narrow for
 * both: the channel keeps its place under it (styles.css) and is out of
 * reach, no focus, input or reading, even of a part that shows itself. */
function useCoveredByThread(thread: string | undefined): boolean {
  const over = useThreadOverChannel();
  return over && thread !== undefined;
}

/** After the thread closes, the focus goes back to where it was opened
 * from: the root's replies in the feed, else the root, else the feed's
 * tab stop when the root has scrolled out of the rendered rows. */
function returnToRoot(frame: HTMLElement | null, rootId: string) {
  requestAnimationFrame(() => {
    const feed = frame?.querySelector('.chat-main');
    const root = feed?.querySelector<HTMLElement>(`article[data-key="${CSS.escape(rootId)}"]`);
    const to =
      root?.querySelector<HTMLElement>('.msg-thread button') ??
      root ??
      feed?.querySelector<HTMLElement>('article[tabindex="0"]');
    to?.focus();
  });
}

/** Where `target` is: the channel's feed when no thread is open or it
 * is the open thread's root, else the thread's replies. */
function targets(thread: string | undefined, target: string | undefined) {
  const inThread = thread !== undefined && target !== thread;
  return { channel: inThread ? undefined : target, thread: inThread ? target : undefined };
}

/** Marks the channel read up to its newest message while a member looks at
 * it (useAttended), once per message and per answer that closes there
 * (readMark), and again on Escape (after "Mark unread"), as in Slack. What
 * comes while they look elsewhere is read when they are back. */
function useReadUpTo(channel: Channel | undefined, items: Message[]) {
  const markRead = useMarkRead(channel?.id ?? '');
  const marked = useRef('');
  const attended = useAttended();
  const { mutate } = markRead;
  const { id, key } = readMark(items) ?? { id: '', key: '' };
  useEffect(() => {
    if (!attended || !channel?.role || !id || key === marked.current) return;
    marked.current = key;
    mutate(id);
  }, [attended, channel?.role, id, key, mutate]);
  useShortcut(channel?.role && id ? 'Escape' : false, () => {
    if (id) mutate(id);
  });
}

/** In place of the composer of a direct conversation whose other members
 * are all deactivated, as Mattermost and Slack say it: it is read-only. */
function DeactivatedNote({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  const names = useNames();
  const others = (channel.directMembers ?? []).filter((id) => id !== me);
  const text =
    others.length === 1
      ? t('chat.direct.deactivated', { name: names(others[0] ?? '') })
      : t('chat.direct.deactivatedGroup');
  return (
    <div className="chat-join">
      <Notice variant="line" tone="warn">
        <NoticeTitle>{text}</NoticeTitle>
      </Notice>
    </div>
  );
}

/** The composer for members, a note for an announcement channel's
 * readers; a join button for a public channel's visitors. */
function Footer({ channel, place }: { channel: Channel; place: string }) {
  const { t } = useTranslation();
  const join = useJoinChannel();
  if (channel.role !== undefined) {
    if (channel.archived) return null;
    if (channel.deactivated) return <DeactivatedNote channel={channel} />;
    if (!voiceIn(channel).post) return <ReaderNote channel={channel} />;
    return <Composer channelId={channel.id} place={place} />;
  }
  if (channel.kind !== 'public') return null;
  return (
    <div className="chat-join">
      <Notice variant="line">
        <NoticeTitle>{t('chat.channel.visitor')}</NoticeTitle>
      </Notice>
      <Button
        loading={join.isPending}
        onClick={() => {
          join.mutate(channel.id);
        }}
      >
        {t('chat.channels.join', { name: channel.name })}
      </Button>
      <ErrorText error={join.error} />
    </div>
  );
}
