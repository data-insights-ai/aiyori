// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { toast } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { closingItem } from '../../../ui/page/menus';
import { type Message, useChannel } from '../../chat';
import { useTranslateMessage } from './translationQueries';

/** "Translate" in a message's menu, and "Translate thread" on a thread's
 * first message or a reply: into the reader's language, for them alone.
 * Only for a message with text in a conversation that is not end-to-end
 * encrypted and whose assistants are not off. */
export function TranslateItems({ message, close }: { message: Message; close: () => void }) {
  const { t, i18n } = useTranslation();
  const translate = useTranslateMessage();
  const channel = useChannel(message.channelId).data;
  const shown =
    channel !== undefined &&
    !channel.encrypted &&
    channel.agentMode !== 'off' &&
    message.markdown !== '';
  if (!shown) return null;
  const item = closingItem(close);
  const rootId = message.threadRootId ?? message.id;
  const run = (thread: boolean) => {
    // The menu that asks is gone by the time the answer is there.
    translate
      .mutateAsync({
        messageId: message.id,
        rootId: thread ? rootId : message.id,
        thread,
        language: i18n.resolvedLanguage ?? i18n.language,
      })
      .catch(() => {
        toast({ title: t('agents.translation.failed') });
      });
  };
  const inThread = message.threadRootId !== undefined || message.replyCount > 0;
  return (
    <>
      {item(t('agents.translation.translate'), () => {
        run(false);
      })}
      {inThread &&
        item(t('agents.translation.translateThread'), () => {
          run(true);
        })}
    </>
  );
}
