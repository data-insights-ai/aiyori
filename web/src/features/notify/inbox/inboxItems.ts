// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { showOpen } from '../../../worker/rules';
import { type Channel, chatKeys, useMyChannels } from '../../chat';
import { type FollowedThread, useMyThreads } from '../../chat/threads';
import {
  type Inbox,
  type Notification,
  notifyKeys,
  placeOf,
  useConversationName,
  useDescribe,
  useInbox,
  useNotificationSettings,
} from '..';

/** What an item of the inbox is about. */
export type Kind =
  | 'mention'
  | 'direct'
  | 'thread'
  | 'reminder'
  | 'agent'
  | 'actionItem'
  | 'poll'
  | 'channel'
  | 'membership'
  | 'reaction';

/** The kind of a notification besides a mention, by its source: a reminder,
 * an action item, a poll that waits for a vote, a change of a membership
 * through a linked group, and news of an agent for any other. */
function kindOf(n: Notification): Kind {
  if (n.source === 'reminder' || n.source === 'actionItem' || n.source === 'poll') return n.source;
  return n.source.startsWith('group') ? 'membership' : 'agent';
}

/** How an item is done: its notification read, or its conversation or
 * thread read up to the newest message. */
type Done =
  { notification: string } | { channelId: string } | { channelId: string; threadRootId: string };

/** One thing that needs the person, the newest first in the inbox. */
export interface Item {
  key: string;
  kind: Kind;
  at: string;
  title: string;
  where?: string;
  count?: number;
  place: ReturnType<typeof placeOf>;
  done: Done;
}

/** The inbox as one list of items, newest first. Its unread conversations
 * and threads come from chat's lists, which follow their positions (ADR
 * 0032), and not from the inbox's answer, which every new message would
 * make stale. */
export function useInboxItems(me: string): (inbox: Inbox) => Item[] {
  const { t } = useTranslation();
  const describe = useDescribe(me);
  const name = useConversationName(me);
  const fromNotification = (kind: Kind) => (n: Notification) => {
    const { title, detail } = describe(n);
    const item: Item = {
      key: n.id,
      kind,
      at: n.createdAt,
      title,
      place: placeOf(n),
      done: { notification: n.id },
    };
    if (detail) item.where = detail;
    return item;
  };
  const unread = useUnreadConversations();
  const threads = useMyThreads(true).data?.pages.flatMap((p) => p.items) ?? [];
  const fromConversation = (c: Channel): Item => ({
    key: c.id,
    kind: c.kind === 'direct' ? 'direct' : 'channel',
    at: c.lastActivityAt ?? c.createdAt,
    title: name(c.id),
    ...countOf(c),
    place: placeOf({ channelId: c.id }),
    done: { channelId: c.id },
  });
  return (inbox) =>
    [
      ...inbox.mentions.map(fromNotification('mention')),
      ...inbox.notifications.map((n) => fromNotification(kindOf(n))(n)),
      ...inbox.reactions.map(fromNotification('reaction')),
      ...unread.map(fromConversation),
      ...threads.map((th: FollowedThread): Item => {
        const { channelId, id: threadRootId } = th.root;
        return {
          key: threadRootId,
          kind: 'thread',
          at: th.root.lastReplyAt ?? th.root.createdAt,
          title: t('inbox.threadIn', { where: name(channelId) }),
          count: th.unreadCount,
          place: placeOf({ channelId, threadRootId }),
          done: { channelId, threadRootId },
        };
      }),
    ].sort((a, b) => b.at.localeCompare(a.at));
}

/** The reads Activity is made of besides the inbox: without one of them
 * its items are not all there, and nobody is caught up yet. The threads
 * come by pages. */
export function useItemReads() {
  const threads = useMyThreads(true);
  const reads = [useMyChannels(), useNotificationSettings(), threads];
  return {
    pending: reads.some((r) => r.isPending),
    // Without data only: a refetch that fails keeps what there is.
    error: reads.find((r) => r.isError && r.data === undefined)?.error ?? null,
    threads,
  };
}

/** The id of the newest message of a conversation or a thread. */
async function newest(done: { channelId: string; threadRootId?: string }) {
  const { data, error, response } = done.threadRootId
    ? await api.GET('/messages/{messageId}/replies', {
        params: { path: { messageId: done.threadRootId }, query: { limit: 1 } },
      })
    : await api.GET('/channels/{channelId}/messages', {
        params: { path: { channelId: done.channelId }, query: { limit: 1 } },
      });
  if (error) fail(error, response);
  return data.items[0]?.id;
}

/** Marks items done: a notification read; a conversation or a thread read
 * up to its newest message, and its notifications with it but the
 * reactions, which go by the ids of the entries listed, so a reaction that
 * came after the list stays. A notification that is gone counts as done;
 * the inbox is fetched again at the end. */
export function useMarkDone() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (items: Item[]) => {
      for (const { done } of items) {
        if ('notification' in done) {
          const { error, response } = await api.POST('/notifications/{notificationId}/read', {
            params: { path: { notificationId: done.notification } },
          });
          // Gone already: a new reaction replaced its entry under a new id,
          // unread, which the refetch below shows; the rest go on.
          if (error && response.status !== 404) fail(error, response);
          continue;
        }
        const id = await newest(done);
        if (!id) continue;
        const { error, response } =
          'threadRootId' in done
            ? await api.POST('/messages/{messageId}/read', {
                params: { path: { messageId: done.threadRootId } },
                body: { messageId: id },
              })
            : await api.POST('/channels/{channelId}/read', {
                params: { path: { channelId: done.channelId } },
                body: { messageId: id },
              });
        if (error) fail(error, response);
        const read = await api.POST('/notifications/read', { body: done });
        if (read.error) fail(read.error, read.response);
      }
    },
    onSettled: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: notifyKeys.all }),
        queryClient.invalidateQueries({ queryKey: chatKeys.mine }),
        queryClient.invalidateQueries({ queryKey: chatKeys.threads }),
      ]),
  });
}

/** Whether an item counts toward a badge: everything Activity lists but
 * the reactions to the person's messages, which only show there. */
export const badged = (item: Pick<Item, 'kind'>) => item.kind !== 'reaction';

/** Whether an item asks for the person, which the number on the installed
 * app's icon counts: neither a reaction nor a channel that is only unread. */
const needsPerson = (item: Pick<Item, 'kind'>) => badged(item) && item.kind !== 'channel';

/** The threads the icon's number counts at most: the first page of them,
 * however many Activity loaded. */
const countedThreads = 50;

/** How many items ask for the person, which a push brings too
 * (inbox.Service.OpenItems). */
export function openCount(items: Pick<Item, 'kind'>[]): number {
  const asking = items.filter(needsPerson);
  const threads = asking.filter((i) => i.kind === 'thread').length;
  return asking.length - Math.max(0, threads - countedThreads);
}

/** Keeps the number on the installed app's icon (showOpen) while the app is
 * open, and takes it away as the person signs out. A push may have changed
 * it behind the page's back, so the page sets it again, unchanged or not,
 * with every read and as it comes to the front. */
export function useAppBadge(me: string): void {
  const inbox = useInbox();
  const reads = useItemReads();
  const itemsOf = useInboxItems(me);
  // Until everything is there, the number of the last push stays.
  const open = inbox.data && !reads.pending ? openCount(itemsOf(inbox.data)) : undefined;
  const readAt = Math.max(
    inbox.dataUpdatedAt,
    useMyChannels().dataUpdatedAt,
    reads.threads.dataUpdatedAt,
  );
  useEffect(() => {
    if (open === undefined) return;
    const show = () => {
      if (document.visibilityState === 'visible') void showOpen(open);
    };
    void showOpen(open);
    document.addEventListener('visibilitychange', show);
    return () => {
      document.removeEventListener('visibilitychange', show);
    };
  }, [open, readAt]);
  useEffect(() => () => void showOpen(0), []);
}

/** How many items of Activity a badge counts (badged), from the same list
 * as the page, so the two never differ. */
export function useActivityCount(me: string): number {
  const inbox = useInbox();
  const itemsOf = useInboxItems(me);
  return inbox.data ? itemsOf(inbox.data).filter(badged).length : 0;
}

/** An unread conversation's count: a direct conversation's alone, as a
 * channel's unread messages are not counted (ADR 0032). */
function countOf(c: { unreadCount?: number }): { count?: number } {
  return c.unreadCount === undefined ? {} : { count: c.unreadCount };
}

/** The person's unread conversations as the inbox lists them, from chat's
 * list of conversations, which follows their positions (ADR 0032), and not
 * from the inbox's answer, which every new message would make stale:
 * neither archived nor muted, as the server's inbox has them. */
function useUnreadConversations(): Channel[] {
  const mine = useMyChannels().data;
  const overrides = useNotificationSettings().data?.channels;
  const muted = new Set(overrides?.filter((o) => o.muted).map((o) => o.channelId));
  return (mine ?? []).filter((c) => c.unread === true && !c.archived && !muted.has(c.id));
}
