// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Loading } from '@data-insights-ai/ui';
import { useMutationState, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';

import { composerPlace } from '../actions';
import { MessageList, TargetLost, channelList, useMessageTarget } from '../messages';
import {
  type Channel,
  chatKeys,
  type Message,
  openMessagesAt,
  openNewestMessages,
  type useMessages,
  oldest,
  useChannel,
} from '..';

/** A channel's messages with the way to a linked message: the feed, and
 * the notice when that message cannot be shown. A link or the first
 * unread message beyond the loaded pages opens the pages around it
 * (`openMessagesAt`); from there they load both ways. */
export function ChannelFeed({
  channelId,
  messages,
  items,
  view,
}: {
  channelId: string;
  messages: ReturnType<typeof useMessages>;
  items: Message[];
  view: {
    me: string;
    target: string | undefined;
    /** Where the "new messages" line goes (`useNewMessagesLine`). */
    line: { before: string; loaded: boolean; readAt: string } | undefined;
    onThread: (rootId: string) => void;
    /** Whether the channel's heading is there, which takes focus when
     * the message is lost. */
    headed: boolean;
    /** The conversation's name, for the mark above its first message. */
    name: string;
  };
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const conversation = useChannel(channelId).data;
  const loaded = (messages.data?.pages.length ?? 0) > 0;
  // While the last send failed, the composer says why; "No messages yet"
  // would speak over it.
  const failing =
    useMutationState({
      filters: { mutationKey: chatKeys.post(channelId) },
      select: (m) => m.state.status,
    }).at(-1) === 'error';
  const jump = useMessageTarget(channelList(queryClient, channelId), view.target, items, loaded);
  const { line } = view;
  return (
    <>
      {jump === 'lost' && <TargetLost headed={view.headed} />}
      {messages.isPending && <Loading label={t('ui.loading')} inset="surface" />}
      <MessageList
        label={t('chat.channel.messages')}
        reading={channelId}
        items={items}
        me={view.me}
        {...(messages.isSuccess && !failing ? { empty: emptyOf(conversation, t) } : {})}
        older={{
          has: messages.hasNextPage,
          loading: messages.isFetchingNextPage,
          failed: messages.isFetchNextPageError,
          load: () => void messages.fetchNextPage(),
          beginning: t(
            withOthers(conversation, view.me)
              ? 'chat.channel.beginningDirect'
              : 'chat.channel.beginning',
            {
              name: view.name,
            },
          ),
        }}
        newer={{
          has: messages.hasPreviousPage,
          loading: messages.isFetchingPreviousPage,
          failed: messages.isFetchPreviousPageError,
          load: () => void messages.fetchPreviousPage(),
          toNewest: () => void openNewestMessages(queryClient, channelId),
        }}
        target={jump === 'lost' ? undefined : view.target}
        busy={jump === 'seeking'}
        newLine={
          line && {
            ...line,
            reach: () =>
              openMessagesAt(
                queryClient,
                channelId,
                line.readAt === '' ? { after: oldest } : { around: line.readAt },
              ),
          }
        }
        onOpenThread={view.onThread}
        composer={composerPlace(channelId)}
      />
    </>
  );
}

/** Whether a conversation is a direct one with others: one's own notes
 * would read "your conversation with Ada (you)". */
function withOthers(channel: Channel | undefined, me: string): boolean {
  return channel?.kind === 'direct' && (channel.directMembers ?? []).some((id) => id !== me);
}

/** An empty conversation; an end-to-end encrypted one asks nobody to
 * write first, since its composer may wait until this device can. */
function emptyOf(conversation: { encrypted?: boolean } | undefined, t: TFunction) {
  const title = t('chat.channel.empty');
  return conversation && !conversation.encrypted
    ? { title, body: t('chat.channel.emptyBody') }
    : { title };
}
