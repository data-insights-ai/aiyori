// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { toast } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { usePins, useSetPinned, useSetSaved } from '../organizing';
import { type Message, useChannel } from '..';
import { useVoice, voiceIn } from '../channels';
import { failureText } from '../../../ui/ErrorText';
import { quoteInComposer, useMarkUnread, useSetFollowing } from './messageActionQueries';
import { type Command, messageKeys } from './shortcuts';

/** The link to a message: `/messages/<id>` opens its channel or thread
 * at it, for whoever may read it, and says it is not there to anyone else. */
function permalink(messageId: string): string {
  return `${window.location.origin}/messages/${messageId}`;
}

/** What the "…" menu may offer the reader on this message. */
export interface MenuRights {
  /** The author, while the workspace's window allows. */
  edit: boolean;
  /** The author, or a moderator of an assistant's answer. */
  remove: boolean;
}

/** What the commands open: the thread, the editor, and the forward and
 * delete dialogs. */
export interface Openers {
  onOpenThread?: ((id: string) => void) | undefined;
  onEdit: () => void;
  onForward: () => void;
  onDelete: () => void;
}

/** Whether the reader may act on the message's text: a conversation that
 * is not end-to-end encrypted, a message with text. */
export function useHasText(message: Message): boolean {
  const channel = useChannel(message.channelId).data;
  return channel !== undefined && !channel.encrypted && message.markdown !== '';
}

/** The actions on a message, in the order and with the keys of
 * Mattermost's "…" menu: reply (R), reply with a quote, forward
 * (Shift+F); follow its thread (F), mark unread (U), save (S), pin (P);
 * copy the text (C) and the link (K); edit (E) and delete (Delete). The
 * menu shows them, the keys run them on the focused message
 * (shortcuts.ts). */
export function useMessageCommands(message: Message, rights: MenuRights, open: Openers): Command[] {
  const { t } = useTranslation();
  const all: (Command | false)[] = [
    ...useReplying(message, open),
    ...useOrganizing(message),
    ...useCopying(message),
    rights.edit && {
      id: 'edit',
      group: 4,
      label: t('chat.message.edit'),
      shortcut: messageKeys.edit,
      run: open.onEdit,
    },
    rights.remove && {
      id: 'delete',
      group: 4,
      label: t('chat.message.delete'),
      shortcut: messageKeys.delete,
      tone: 'danger',
      run: open.onDelete,
    },
  ];
  return all.filter((c): c is Command => c !== false);
}

/** Whether the reader may post in the message's conversation: quote it
 * there, pin it (an announcement channel's readers do neither). */
function useWritable(message: Message): boolean {
  const channel = useChannel(message.channelId).data;
  return channel?.role !== undefined && !channel.archived && voiceIn(channel).post;
}

/** Reply in its thread, reply with a quote, forward. */
function useReplying(message: Message, open: Openers): (Command | false)[] {
  const { t } = useTranslation();
  const voice = useVoice(message.channelId);
  const writable = useWritable(message);
  const text = useHasText(message);
  return [
    open.onOpenThread !== undefined &&
      voice.reply && {
        id: 'reply',
        group: 0,
        label: t('chat.thread.reply'),
        shortcut: messageKeys.reply,
        run: () => open.onOpenThread?.(message.id),
      },
    writable &&
      text && {
        id: 'quote',
        group: 0,
        label: t('chat.message.quote'),
        run: () => {
          quoteInComposer(message);
        },
      },
    text && {
      id: 'forward',
      group: 0,
      label: t('chat.message.forward'),
      shortcut: messageKeys.forward,
      run: open.onForward,
    },
  ];
}

/** Follow its thread, mark unread, save, pin. */
function useOrganizing(message: Message): (Command | false)[] {
  const { t } = useTranslation();
  const member = useChannel(message.channelId).data?.role !== undefined;
  const writable = useWritable(message);
  const unread = useMarkUnread();
  const follow = useSetFollowing();
  const save = useSetSaved();
  const pinned = usePins(message.channelId).data?.some((p) => p.message.id === message.id) ?? false;
  const pin = useSetPinned(message.channelId);
  const following = message.following;
  // A key leaves nothing on screen to say it worked, and the menu with its
  // item is gone by the time it is done: a toast says it (WCAG 4.1.3).
  const said = (done: Promise<unknown>, title: string) => {
    done.then(
      () => {
        toast({ title: t(title) });
      },
      (error: unknown) => {
        toast({ title: error instanceof Error ? failureText(error, t) : t('ui.error.unknown') });
      },
    );
  };
  return [
    following !== undefined &&
      message.replyCount > 0 && {
        id: 'follow',
        group: 1,
        label: t(following ? 'chat.thread.unfollow' : 'chat.thread.followThread'),
        shortcut: messageKeys.follow,
        run: () => {
          said(
            follow.mutateAsync({ message, follow: !following }),
            following ? 'chat.thread.unfollowed' : 'chat.thread.followed',
          );
        },
      },
    (member || message.threadRootId !== undefined) && {
      id: 'unread',
      group: 1,
      label: t('chat.message.markUnread'),
      shortcut: messageKeys.unread,
      run: () => {
        said(unread.mutateAsync(message), 'chat.message.markedUnread');
      },
    },
    {
      id: 'save',
      group: 1,
      label: t(message.saved ? 'chat.saved.remove' : 'chat.saved.add'),
      shortcut: messageKeys.save,
      run: () => {
        said(
          save.mutateAsync({ message, saved: !message.saved }),
          message.saved ? 'chat.saved.removed' : 'chat.saved.added',
        );
      },
    },
    writable && {
      id: 'pin',
      group: 2,
      label: t(pinned ? 'chat.message.unpin' : 'chat.message.pin'),
      shortcut: messageKeys.pin,
      run: () => {
        said(
          pin.mutateAsync({ messageId: message.id, pinned: !pinned }),
          pinned ? 'chat.message.unpinned' : 'chat.message.pinned',
        );
      },
    },
  ];
}

/** Copy the text and the link. */
function useCopying(message: Message): (Command | false)[] {
  const { t } = useTranslation();
  const text = useHasText(message);
  const copy = (value: string, copied: string) => {
    navigator.clipboard.writeText(value).then(
      () => {
        toast({ title: t(copied) });
      },
      () => {
        toast({ title: t('chat.message.notCopied') });
      },
    );
  };
  return [
    text && {
      id: 'copyText',
      group: 3,
      label: t('chat.message.copyText'),
      shortcut: messageKeys.copyText,
      run: () => {
        copy(message.markdown, 'chat.message.textCopied');
      },
    },
    {
      id: 'copyLink',
      group: 3,
      label: t('chat.message.copyLink'),
      shortcut: messageKeys.copyLink,
      run: () => {
        copy(permalink(message.id), 'chat.message.linkCopied');
      },
    },
  ];
}
