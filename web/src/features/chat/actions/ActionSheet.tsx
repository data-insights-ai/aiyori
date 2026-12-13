// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Dialog } from '@data-insights-ai/ui';
import type { KeyboardEvent, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { AddReaction, QuickReactions } from '../reactions';
import type { Message } from '..';
import './messageActions.css';
import { MoreItems } from './MoreActions';
import type { Command } from './shortcuts';

/**
 * A message's actions on a phone, as the phone chat apps show them: a sheet
 * from the bottom edge, opened by a long press on the message or by its
 * "…" button, with the quick reactions on top and every action of the "…"
 * menu below as a row of its own. It is the menu's items, so the keys
 * move through them as in the menu.
 */
export function ActionSheet({
  message,
  commands,
  dialog,
  onClose,
}: {
  message: Message;
  commands: readonly Command[];
  dialog: (node: ReactNode) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Dialog
      open
      placement="bottom"
      title={t('chat.message.actions')}
      closeLabel={t('chat.thread.close')}
      onClose={onClose}
    >
      <div className="action-sheet-reactions" role="group" aria-label={t('reactions.label')}>
        <QuickReactions message={message} onDone={onClose} />
        <AddReaction message={message} onDone={onClose} />
      </div>
      <div
        role="menu"
        aria-label={t('chat.message.more')}
        className="action-sheet-menu"
        onKeyDown={moveByKeys}
      >
        <MoreItems message={message} commands={commands} close={onClose} dialog={dialog} />
      </div>
    </Dialog>
  );
}

/** The arrows, Home and End move between the items, as in a menu. */
function moveByKeys(event: KeyboardEvent<HTMLElement>) {
  const items = [...event.currentTarget.querySelectorAll<HTMLElement>('[role^="menuitem"]')];
  const at = items.indexOf(document.activeElement as HTMLElement);
  const to = {
    ArrowDown: Math.min(at + 1, items.length - 1),
    ArrowUp: Math.max(at - 1, 0),
    Home: 0,
    End: items.length - 1,
  }[event.key];
  if (to === undefined) return;
  event.preventDefault();
  items[to]?.focus();
}
