// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { MessageSquareText, Ellipsis } from 'lucide-react';
import { type ReactNode, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { AddReaction, QuickReactions } from '../reactions';
import { ActionSheet } from './ActionSheet';
import { DeleteDialog } from './DeleteDialog';
import { ForwardDialog } from './ForwardDialog';
import { useMessageCommands } from './messageCommands';
import { MoreActions } from './MoreActions';
import { type Command, useMessageShortcuts } from './shortcuts';
import { useMe } from '../../identity';
import { type Message, useChannel } from '..';
import { useVoice } from '../channels';
import { useAuthorRights } from './windows';
import { useTouchLayout } from '../../../ui/media';

/** The hover bar, as Mattermost's: the three quick reactions and the
 * picker (for those who may react), reply in thread (in a channel), and
 * "…" with everything else (MoreActions), so the bar is never empty. Edit
 * and delete are there for the author while the workspace's windows
 * allow; an assistant's answer, which may hang, the channel's owners and
 * admins delete too, as the API lets them.
 *
 * On a touch screen a long press on the message opens the action sheet
 * with all of them (ActionSheet, useMessageTouch), and nothing shows on the
 * message. Its one button, "Message actions", is hidden until the keyboard
 * focuses it (styles.css): the way in for VoiceOver and a keyboard on an
 * iPad, and the single-pointer way for a long press (WCAG 2.5.1). */
export function MessageActions({
  message,
  mine,
  onEdit,
  onOpenThread,
  sheet,
}: {
  message: Message;
  mine: boolean;
  onEdit: () => void;
  onOpenThread?: (id: string) => void;
  /** Whether the action sheet is open, and how it opens or closes. */
  sheet: { open: boolean; set: (open: boolean) => void };
}) {
  const touch = useTouchLayout();
  const { t } = useTranslation();
  const rights = useAuthorRights(message);
  const moderates = useModerates(message);
  const [dialog, setDialog] = useState<ReactNode>();
  const done = () => {
    setDialog(undefined);
  };
  const commands = useMessageCommands(
    message,
    { edit: mine && rights.edit, remove: (mine && rights.remove) || (!mine && moderates) },
    {
      onOpenThread,
      onEdit,
      onForward: () => {
        setDialog(<ForwardDialog message={message} onClose={done} />);
      },
      onDelete: () => {
        setDialog(<DeleteDialog message={message} onClose={done} />);
      },
    },
  );
  const bar = useRef<HTMLDivElement>(null);
  useMessageShortcuts(bar, commands);
  const above = (
    <Above
      // Its open dialog stays when the window changes the buttons beside it.
      key="above"
      message={message}
      commands={commands}
      dialog={dialog}
      setDialog={setDialog}
      sheet={sheet}
    />
  );
  if (touch)
    return (
      <div ref={bar} className="msg-actions">
        <SheetButton
          onOpen={() => {
            sheet.set(true);
          }}
        />
        {above}
      </div>
    );
  return (
    <div ref={bar} className="msg-actions" role="group" aria-label={t('chat.message.actions')}>
      <QuickReactions message={message} />
      <AddReaction message={message} />
      {onOpenThread && <ReplyButton message={message} onOpenThread={onOpenThread} />}
      <MoreActions message={message} commands={commands} dialog={setDialog} />
      {above}
    </div>
  );
}

/** The dialog an action opened and the action sheet, at the end of the
 * page, not inside the bar: on a phone the bar is hidden (display: none)
 * once the focus leaves it, and a modal dialog in it would make the page
 * inert without being shown. */
function Above({
  message,
  commands,
  dialog,
  setDialog,
  sheet,
}: {
  message: Message;
  commands: Command[];
  dialog: ReactNode;
  setDialog: (node: ReactNode) => void;
  sheet: { open: boolean; set: (open: boolean) => void };
}) {
  return createPortal(
    <>
      {dialog}
      {sheet.open && (
        <ActionSheet
          message={message}
          commands={commands}
          dialog={setDialog}
          onClose={() => {
            sheet.set(false);
          }}
        />
      )}
    </>,
    document.body,
  );
}

/** The button that opens the action sheet on a touch screen, named as
 * the sheet. */
function SheetButton({ onOpen }: { onOpen: () => void }) {
  const { t } = useTranslation();
  return (
    <Button
      variant="ghost"
      size="sm"
      iconOnly
      aria-label={t('chat.message.actions')}
      aria-haspopup="dialog"
      onClick={onOpen}
    >
      <Ellipsis aria-hidden />
    </Button>
  );
}

/** Whether the reader may delete this assistant's answer: an admin, or an
 * owner of its channel. */
function useModerates(message: Message): boolean {
  const admin = useMe().data?.role === 'admin';
  const owner = useChannel(message.channelId).data?.role === 'owner';
  return message.answer !== undefined && (admin || owner);
}

/** Reply in the thread, for those who may reply there: not an
 * announcement channel's readers while readers do not reply. */
function ReplyButton({
  message,
  onOpenThread,
}: {
  message: Message;
  onOpenThread: (id: string) => void;
}) {
  const { t } = useTranslation();
  if (!useVoice(message.channelId).reply) return null;
  return (
    <Button
      variant="ghost"
      size="sm"
      iconOnly
      aria-label={t('chat.thread.reply')}
      title={t('chat.thread.reply')}
      onClick={() => {
        onOpenThread(message.id);
      }}
    >
      <MessageSquareText aria-hidden />
    </Button>
  );
}
