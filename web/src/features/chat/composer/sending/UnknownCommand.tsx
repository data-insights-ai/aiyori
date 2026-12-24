// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ConfirmDialog } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

/** The `/word` a text starts with; a path (/etc/hosts) is none. */
function commandLike(text: string): string | undefined {
  return /^\/([\p{L}\p{N}_-]+)(?=\s|$)/u.exec(text.trim())?.[1];
}

/** The question before a text that starts like a command, which nothing
 * ran, goes out as a message: a mistyped `/remind` is a note to oneself,
 * not to everyone. */
export function useUnknownCommand(text: string) {
  const [name, setName] = useState<string>();
  return {
    name,
    /** Asks when the text starts like a command, and says whether it did. */
    ask: () => {
      const found = commandLike(text);
      setName(found);
      return found !== undefined;
    },
    close: () => {
      setName(undefined);
    },
  };
}

/** The question itself. */
export function UnknownCommand({
  name,
  close,
  send,
}: {
  name: string | undefined;
  close: () => void;
  send: () => void;
}) {
  const { t } = useTranslation();
  if (name === undefined) return null;
  return (
    <ConfirmDialog
      open
      tone="neutral"
      title={t('chat.composer.unknownCommand.title', { name })}
      body={t('chat.composer.unknownCommand.body')}
      confirmLabel={t('chat.composer.unknownCommand.send')}
      cancelLabel={t('chat.composer.unknownCommand.back')}
      onConfirm={send}
      onClose={close}
    />
  );
}
