// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type AppShortcut, ShortcutHelp } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useModShortcut } from '../..';
import { messageKeys } from './shortcuts';

const apple = /Mac|iPhone|iPad/.test(navigator.userAgent);

/** The app's keys outside a message: each its spelling and what it does. */
const globalKeys = [
  { keys: ['mod', 'K'], does: 'switcher' },
  { keys: ['Alt', '↑'], does: 'previous' },
  { keys: ['Alt', '↓'], does: 'next' },
  { keys: ['Esc'], does: 'markRead' },
  { keys: ['↑'], does: 'editLast' },
] as const;

/**
 * The list of keyboard shortcuts: the design system's ShortcutHelp, which
 * opens on "?", with the app's keys first; its own "?" row names the
 * second key. Ctrl+/ (⌘/ on a Mac) opens it too, as in Slack, from a text
 * field as well.
 */
export function ShortcutsHelp() {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  useModShortcut('/', () => {
    setOpen(true);
  });
  const spell = (keys: readonly string[]) =>
    keys
      .map((k) => {
        if (k === 'mod') return apple ? '⌘' : t('chat.keys.ctrl');
        if (k === 'shift') return t('chat.keys.shift');
        if (k === 'Delete') return t('chat.keys.delete');
        return k.length === 1 ? k.toUpperCase() : k;
      })
      .join('+');
  const appKeys: AppShortcut[] = [
    ...globalKeys.map((g) => ({ keys: [spell(g.keys)], what: t(`chat.keys.global.${g.does}`) })),
    ...Object.entries(messageKeys).map(([does, s]) => ({
      keys: [spell('shift' in s ? ['shift', s.key] : [s.key])],
      what: t('chat.keys.onMessage', { what: t(`chat.keys.message.${does}`) }),
    })),
  ];
  return (
    <ShortcutHelp
      title={t('chat.keys.title')}
      closeLabel={t('chat.keys.close')}
      labels={{
        search: t('chat.keys.page.search'),
        create: t('chat.keys.page.create'),
        edit: t('chat.keys.page.edit'),
        help: t('chat.keys.global.help', { key: spell(['mod', '/']) }),
        close: t('chat.keys.page.close'),
      }}
      appKeys={appKeys}
      open={open}
      onOpenChange={setOpen}
    />
  );
}
