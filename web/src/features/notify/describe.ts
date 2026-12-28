// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';

import { messageLink, useKnownGroups, useMyChannels, useTitle } from '../chat';
import type { Notification } from './queries';
import { useNames } from '../people/directory';

/** Where a notification leads: its conversation, with the thread open for
 * a reply; a reaction, to the message itself; a skill proposal, to Waiting for you in Activity;
 * stored files the malware scanner blocked, to its settings; a workflow's
 * notice, to the workflow on its channel's Workflows tab, or of no
 * conversation to the activity; a reminder of a text, which
 * is in none, to the reminders. */
export function placeOf(
  n: Pick<Notification, 'channelId' | 'threadRootId'> &
    Partial<Pick<Notification, 'source' | 'subject' | 'messageId'>>,
) {
  if (n.source === 'skillProposal') return { to: '/activity' as const };
  if (n.source === 'storedFilesBlocked') return { to: '/admin/scanning' as const };
  if (n.channelId === undefined && isWorkflowNotice(n.source)) return { to: '/activity' as const };
  if (isWorkflowNotice(n.source) && n.subject?.kind === 'workflow') {
    return {
      to: '/channels/$channelId/details/$tab' as const,
      params: { channelId: n.channelId ?? '', tab: 'workflows' },
      search: { workflow: n.subject.id },
    };
  }
  if (n.channelId === undefined) return { to: '/reminders' as const };
  // The message is an older one, which the conversation's end does not show.
  if (n.source === 'reaction' && n.messageId !== undefined) {
    const thread = n.threadRootId === undefined ? {} : { threadRootId: n.threadRootId };
    return messageLink({ id: n.messageId, channelId: n.channelId, ...thread });
  }
  return {
    to: '/channels/$channelId' as const,
    params: { channelId: n.channelId ?? '' },
    search: n.threadRootId ? { thread: n.threadRootId } : {},
  };
}

/** Where a notification of no conversation is from. */
function placeName(n: Notification, t: (key: string) => string) {
  if (n.source === 'skillProposal') return t('notify.skillsPlace');
  if (n.source === 'storedFilesBlocked') return t('notify.scanningPlace');
  if (isWorkflowNotice(n.source)) return t('notify.workflowsPlace');
  return t('notify.reminderText');
}

/** A workflow's notice to its owner: of no conversation once the owner can
 * no longer reach the workflow's channel, which it then does not name. */
function isWorkflowNotice(source: Notification['source'] | undefined) {
  return (
    source === 'workflowPaused' || source === 'workflowRunFailed' || source === 'workflowConfirm'
  );
}

/** The name of a conversation by id, as the sidebar shows it. */
export function useConversationName(me: string) {
  const { t } = useTranslation();
  const title = useTitle();
  const mine = useMyChannels();
  return (channelId: string | undefined) => {
    const c = mine.data?.find((x) => x.id === channelId);
    return c ? title(c, me) : t('notify.someConversation');
  };
}

/** What a notification says: who did what, and where; a change through
 * a linked group names the group. */
export function useDescribe(me: string) {
  const { t } = useTranslation();
  const name = useNames();
  const where = useConversationName(me);
  const groups = useKnownGroups();
  const group = (id: string | undefined) => {
    const g = groups?.find((x) => x.id === id);
    return g ? `@${g.handle}` : t('notify.someGroup');
  };
  return (n: Notification) => {
    const title = n.reactions
      ? reactedTitle(n.reactions, name, t)
      : t(`notify.source.${sourceOf(n)}`, {
          name: n.actorId ? name(n.actorId) : '',
          group: group(n.subject?.kind === 'group' ? n.subject.id : undefined),
        });
    return {
      // An important or urgent message says so first, as its push does.
      title: n.priority ? t(`notify.priority.${n.priority}`, { title }) : title,
      detail: n.channelId === undefined ? placeName(n, t) : where(n.channelId),
    };
  };
}

/** The text key of a notification'''s source: an assistant'''s answer that
 * waits for the person has its own beside one that failed, and an action
 * item the person took on themselves names nobody who gave it. */
function sourceOf(n: Notification): string {
  if (n.source === 'actionItem' && !n.actorId) return 'actionItemOwn';
  return n.source === 'assistant' && n.answer === 'waiting' ? 'assistantWaiting' : n.source;
}

/** "Anna, Ben and 2 others reacted 👍 🎉 to your message": the latest two
 * reactors by name, the rest counted, and every emoji. */
function reactedTitle(
  r: NonNullable<Notification['reactions']>,
  name: (id: string) => string,
  t: TFunction,
) {
  const [first, second] = r.userIds.map(name);
  const emoji = r.emoji.join(' ');
  if (r.people > 2) return t('notify.reacted.more', { first, second, emoji, count: r.people - 2 });
  if (second) return t('notify.reacted.two', { first, second, emoji });
  return t('notify.reacted.one', { first, emoji });
}
