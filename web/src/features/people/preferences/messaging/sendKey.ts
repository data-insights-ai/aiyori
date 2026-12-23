// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { composing } from '../../../../ui/composing';
import { usePreferenceValues } from '../queries';

/** Whether a key press sends the message, by the person's send key: Enter
 * (Shift+Enter adds a line), or Ctrl+Enter or Cmd+Enter (Enter adds a
 * line). Never while an input method composes a word. */
function sendsOn(sendKey: 'enter' | 'modEnter', event: KeyboardEvent): boolean {
  if (event.key !== 'Enter' || composing(event)) return false;
  return sendKey === 'enter' ? !event.shiftKey : event.ctrlKey || event.metaKey;
}

/** The composer's send key: whether a key press sends, and the hint. On a
 * touch screen Enter adds a line, as a touch keyboard has no Shift to hold,
 * and the send button sends; a keyboard attached to it still sends with
 * Ctrl or Cmd and Enter. No hint is shown there. */
export function useSendKey(touch = false) {
  const { t } = useTranslation();
  const { sendKey } = usePreferenceValues();
  const key = touch ? 'modEnter' : sendKey;
  return {
    sends: (event: KeyboardEvent) => sendsOn(key, event),
    hint: touch
      ? undefined
      : t(sendKey === 'enter' ? 'chat.composer.hint.enter' : 'chat.composer.hint.modEnter'),
  };
}
