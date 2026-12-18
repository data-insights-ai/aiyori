// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Mail } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import type { ComposerAction } from '../../slots';
import { useChannel } from '../../chat';
import { PickerTool } from '../../../ui/composerTools';
import { MailPicker } from './MailPicker';
import { useHasMyMail } from './myMailQueries';

/** A mail of the person's own Gmail in the composer, once they granted
 * their mail: a tool in its "+" that
 * finds a mail and puts the part they choose into the text as a quoted
 * card, one step they can undo; sent, it is a message like any other.
 * None in an end-to-end encrypted conversation, whose text the server
 * must not read (ADR 0006). */
export const myMailAction: ComposerAction = function useMyMailAction(context) {
  const { t } = useTranslation();
  const reads = useHasMyMail();
  const encrypted = useChannel(context.channelId).data?.encrypted ?? true;
  if (!reads || encrypted) return {};
  return {
    buttonOrder: 16,
    button: () => (
      <PickerTool
        label={t('google.myMail.pick')}
        icon={<Mail aria-hidden />}
        picker={({ onClose, onDone }) => (
          <MailPicker
            onClose={onClose}
            onPick={(markdown) => {
              const text = context.text.trimEnd();
              context.revise(`${text}${text === '' ? '' : '\n\n'}${markdown}\n\n`);
              onDone();
            }}
          />
        )}
      />
    ),
  };
};
