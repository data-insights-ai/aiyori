// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What conversations and places are called, and where they open.
import { useTranslation } from 'react-i18next';

import { type Channel, useMyChannels } from './queries';
import { useMe } from '../identity';
import { useNames } from '../people/directory';

/** What a conversation is called: #name, the other people of a direct
 * one, or one's own name and "(you)" for the notes to self. */
export function useTitle() {
  const { t } = useTranslation();
  const name = useNames();
  return (channel: Channel, me: string) => {
    if (channel.name !== undefined) return `#${channel.name}`;
    const others = (channel.directMembers ?? []).filter((id) => id !== me);
    return others.length === 0
      ? t('chat.direct.self', { name: name(me) })
      : others.map(name).join(', ');
  };
}
/** A name or status as a bidi isolate (U+2068…U+2069) for a sentence
 * that holds it, as `<bdi>` does in markup: right-to-left text or a
 * direction mark in it cannot turn the words around it. */
export const isolated = (text: string) => `\u2068${text}\u2069`;

/** What a place is called in the lists: "#general", "Bob" or "Thread in
 * #general"; a conversation the person no longer has says so. */
export function usePlaceName() {
  const { t } = useTranslation();
  const title = useTitle();
  const me = useMe().data?.id ?? '';
  const mine = useMyChannels().data ?? [];
  return (channelId: string, threadRootId?: string) => {
    const channel = mine.find((c) => c.id === channelId);
    if (!channel) return t('schedule.drafts.unknownPlace');
    const name = title(channel, me);
    return threadRootId === undefined ? name : t('schedule.drafts.inThread', { place: name });
  };
}

/** Where a place opens: the channel, with its thread when it has one. */
export function placeLink(channelId: string, threadRootId?: string) {
  return {
    to: '/channels/$channelId' as const,
    params: { channelId },
    search: threadRootId === undefined ? {} : { thread: threadRootId },
  };
}

/** Where a message opens: the channel at a message of the channel, its
 * thread at a reply. Every link to one message uses it (its permalink,
 * search, pins, saved). */
export function messageLink(m: { id: string; channelId: string; threadRootId?: string }) {
  return {
    to: '/channels/$channelId' as const,
    params: { channelId: m.channelId },
    search:
      m.threadRootId === undefined ? { message: m.id } : { thread: m.threadRootId, message: m.id },
  };
}
