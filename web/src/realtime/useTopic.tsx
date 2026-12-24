// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';

import type { RealtimeEvent } from './contract';
import { keysFor } from './events';
import { invalidatorOf } from './invalidator';
import { realtimeSource } from './source';

/** How many mounted components follow each topic. */
const followers = new Map<string, number>();

/** Counts one follower more or fewer of a topic and returns how many are left. */
function follow(topic: string, by: 1 | -1) {
  const left = (followers.get(topic) ?? 0) + by;
  if (left > 0) followers.set(topic, left);
  else followers.delete(topic);
  return left;
}

/** How many conversations a page follows beside the one on screen. A
 * connection may hold 50 subscriptions of its own (ADR 0032); a subscribe
 * past that is refused, so the page keeps under it, with room for the
 * workspace's topics and the conversation and thread a person opens from
 * the page. */
export const maxShownConversations = 40;

/** The followers of each conversation beside the one on screen, for all
 * lists and live blocks of the page together. */
const beside = new Map<string, number>();

/** Takes one of the page's places for a topic beside the one on screen;
 * false when all are taken. */
function takePlace(topic: string) {
  const had = beside.get(topic) ?? 0;
  if (had === 0 && beside.size >= maxShownConversations) return false;
  beside.set(topic, had + 1);
  return true;
}

function leavePlace(topic: string) {
  const left = (beside.get(topic) ?? 0) - 1;
  if (left > 0) beside.set(topic, left);
  else beside.delete(topic);
}

/** The conversation whose own topic this is, if it is one. */
function conversationOf(topic: string) {
  return topic.startsWith('channel:') ? topic.slice('channel:'.length) : undefined;
}

/** Follows a topic while the component is mounted and refetches what its
 * events make stale, each key once per burst (`invalidator.ts`); `onEvent`
 * also hears each, for news that is no query (typing).
 *
 * A conversation's topic is followed only while the conversation is on
 * screen. Once nothing follows it any more, what it showed is stale: its
 * changes are no longer heard, so `channel.stale` marks its queries
 * and they refetch when it is opened again. The check waits a tick, so a
 * component that follows the topic again at once (a re-render, the thread
 * panel beside the channel) costs no refetch.
 *
 * `shown` says the topic's conversation is on screen (the default). Only
 * then does the first subscription read it once more (`channel.opened`):
 * a list that follows the conversations of its rows shows none of them,
 * and would otherwise fetch each row's conversation again. Of these the
 * page follows maxShownConversations at most; one past them is not heard,
 * and what it showed is stale once it is gone. */
export function useTopic(
  topic: string | undefined,
  onEvent?: (event: RealtimeEvent) => void,
  shown = true,
) {
  const queryClient = useQueryClient();
  useEffect(() => {
    if (!topic) return;
    let stop: (() => void) | undefined;
    let cancelled = false;
    const stale = invalidatorOf(queryClient);
    const placed = shown || takePlace(topic);
    if (placed) follow(topic, 1);
    void realtimeSource().then((source) => {
      if (cancelled || !placed) return;
      stop = source.subscribe(topic, (event) => {
        if (event.type === 'channel.opened' && !shown) return;
        onEvent?.(event);
        stale(keysFor(event), event.type === 'resync');
      });
    });
    return () => {
      cancelled = true;
      stop?.();
      const channelId = conversationOf(topic);
      if (placed && !shown) leavePlace(topic);
      if ((placed && follow(topic, -1) > 0) || !channelId) return;
      setTimeout(() => {
        if (!followers.has(topic)) stale(keysFor({ type: 'channel.stale', channelId }));
      }, 0);
    };
  }, [topic, queryClient, onEvent, shown]);
}

/** The topics of everyone signed in: their own, on which they also hear
 * how each of their conversations stands (channel.advanced) and of news in
 * the threads they follow (thread.advanced), the public channel list, the
 * directory of names and avatars. What others see of people (presence,
 * status, do not disturb) comes on the connection itself (chat/presence). A conversation's own topic is followed by the page that shows
 * it. A guest follows only its own: the others speak of the whole
 * workspace (docs/explanation/guests.md). */
export function SignedInTopics({ me, guest = false }: { me: string; guest?: boolean }) {
  useTopic(`user:${me}`);
  useTopic(guest ? undefined : 'public-channels');
  useTopic(guest ? undefined : 'directory');
  return null;
}

function ConversationTopic({ id }: { id: string }) {
  useTopic(`channel:${id}`, undefined, false);
  return null;
}

/** Follows the conversations a page shows messages of beside its own
 * state (the saved messages, the messages reminders are about, the
 * followed threads): an edit there reaches the page, which does not show
 * the conversation itself. `ids` are the rows' conversations in the order
 * of the rows; those of the first maxShownConversations distinct ones are
 * followed, which are the rows a person sees first. A row further down
 * shows a change of its message when the page is opened again. */
export function ConversationTopics({ ids }: { ids: readonly string[] }) {
  const shown = [...new Set(ids)].slice(0, maxShownConversations).sort();
  return shown.map((id) => <ConversationTopic key={id} id={id} />);
}
