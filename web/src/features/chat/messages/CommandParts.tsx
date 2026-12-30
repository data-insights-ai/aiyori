// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import type { Message } from '..';
import { usePeople } from '../../people/directory';
import { Markdown } from '../markdown';

type Command = NonNullable<Message['command']>;

/** A command as the person typed it, and folded under it what the
 * workflow asked the agent for them. */
export function CommandQuestion({ message }: { message: Message }) {
  const { t } = useTranslation();
  return (
    <>
      <Markdown id={`${message.id}-command`} text={message.command?.text ?? ''} />
      <details className="msg-command">
        <summary>{t('chat.message.commandAsked')}</summary>
        <Markdown id={message.id} text={message.markdown} />
      </details>
    </>
  );
}

/** Above an assistant's answer: who typed which command it answers. */
export function CommandLine({ command }: { command: Command }) {
  const { t } = useTranslation();
  const name = usePeople()(command.userId).displayName;
  return (
    <div className="msg-command">
      <p className="msg-context">{t('chat.message.commandTyped', { name })}</p>
      <Markdown id={`${command.userId}-command`} text={command.text} />
    </div>
  );
}
