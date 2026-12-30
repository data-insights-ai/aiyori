// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Menu, MenuDivider, MenuItem, MenuSubmenu } from '@data-insights-ai/ui';
import { Ellipsis } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Message } from '..';
import { type MessageMenuPart, slot } from '../../slots';
import { editHelpKey } from './messageActionQueries';
import type { Command, Shortcut } from './shortcuts';
import { writeKept } from '../../../ui/keptState';
import { PartBoundary } from '../../../ui/PartBoundary';

/** A shortcut as `aria-keyshortcuts` spells it, and as the reader's
 * keyboard prints it, for the item's key caps. */
function useKeys() {
  const { t } = useTranslation();
  return (s: Shortcut) => {
    const key = s.key.length === 1 ? s.key.toUpperCase() : s.key;
    const shown = s.key === 'Delete' ? t('chat.keys.delete') : key;
    return {
      shortcut: s.shift ? `Shift+${key}` : key,
      shortcutLabel: s.shift ? `${t('chat.keys.shift')}+${shown}` : shown,
    };
  };
}

/**
 * Every action beyond the hover bar's, as Mattermost's "…": the commands
 * with their keys (messageCommands.ts), the features' parts, and a part
 * with a submenu (Remind) as an item that opens it beside.
 */
export function MoreActions({
  message,
  commands,
  dialog,
}: {
  message: Message;
  commands: readonly Command[];
  dialog: (node: ReactNode) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <Menu
      open={open}
      onOpenChange={setOpen}
      label={t('chat.message.more')}
      align="end"
      trigger={(props) => (
        <Button
          {...props}
          variant="ghost"
          size="sm"
          iconOnly
          aria-label={t('chat.message.more')}
          title={t('chat.message.more')}
        >
          <Ellipsis aria-hidden />
        </Button>
      )}
    >
      <MoreItems
        message={message}
        commands={commands}
        dialog={dialog}
        close={() => {
          setOpen(false);
        }}
      />
    </Menu>
  );
}

/** The menu's items, in a Menu at a desk and in the action sheet on a
 * phone; `close` closes either. */
export function MoreItems({
  message,
  commands,
  close,
  dialog,
}: {
  message: Message;
  commands: readonly Command[];
  close: () => void;
  dialog: (node: ReactNode) => void;
}) {
  const { t } = useTranslation();
  const keys = useKeys();
  const item = (c: Command) => (
    <MenuItem
      key={c.id}
      {...(c.tone ? { tone: c.tone } : {})}
      {...(c.shortcut ? keys(c.shortcut) : {})}
      onSelect={() => {
        close();
        c.run();
      }}
    >
      {c.label}
    </MenuItem>
  );
  const group = (g: number) => commands.filter((c) => c.group === g).map(item);
  const edit = commands.find((c) => c.id === 'edit');
  const editWithHelp =
    edit &&
    (() => {
      writeKept(editHelpKey(message.id), true);
      edit.run();
    });
  const parts = (place: MessageMenuPart['place']) =>
    slot('messageMenu')
      .filter((part) => part.place === place)
      .map((part, i) =>
        part.submenu ? (
          <MenuSubmenu key={i} label={t(part.submenu)} backLabel={t('chat.message.back')}>
            <PartBoundary>
              <part.Part message={message} close={close} dialog={dialog} />
            </PartBoundary>
          </MenuSubmenu>
        ) : (
          <PartBoundary key={`${place ?? ''}${String(i)}`}>
            <part.Part
              message={message}
              close={close}
              dialog={dialog}
              editWithHelp={editWithHelp}
            />
          </PartBoundary>
        ),
      );
  const rest = commands.filter((c) => c.group === 4 && c !== edit).map(item);
  const shown = [
    group(0),
    [...group(1), ...parts(undefined), ...group(2)],
    [...group(3), ...parts('text')],
    [...(edit ? [item(edit), ...parts('edit')] : []), ...rest],
  ].filter((g) => g.some(Boolean));
  return shown.map((g, i) => (
    <MenuGroupless key={i} divider={i > 0}>
      {g}
    </MenuGroupless>
  ));
}

/** A run of items, after a divider but the first. */
function MenuGroupless({ divider, children }: { divider: boolean; children: ReactNode }) {
  return (
    <>
      {divider && <MenuDivider />}
      {children}
    </>
  );
}
