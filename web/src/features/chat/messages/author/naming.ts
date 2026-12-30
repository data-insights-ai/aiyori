// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { regional } from '../../../../i18n/regional';
import { zoned } from '../../../../ui/when';
import { useTimeZone } from '../../../people';
import { usePeople } from '../../../people/directory';
import { useClock } from '../../../people/preferences';
import type { Message } from '../..';

/** Whether a message is what a workflow asked an agent because a person
 * typed its command: it reads as theirs, with what they typed. An
 * assistant's answer to a command stays the assistant's. A sealed message
 * is always its sender's: only who sealed it is proven, and the server
 * could name anyone here. */
export const asked = (message: Message): boolean =>
  message.command !== undefined &&
  message.ciphertext === undefined &&
  message.answer === undefined &&
  !message.deleted;

/** The account a message shows as its author. */
export const shownAuthor = (message: Message): string =>
  message.command && asked(message) ? message.command.userId : message.authorId;

/** The text a message shows first: the command, where it was typed. */
export const shownText = (message: Message): string =>
  message.command && asked(message) ? message.command.text : message.markdown;

/** A message's author (from the directory) and time as shown, in the
 * workspace's time zone, and the label that names it. */
export function useMessageNaming(message: Message) {
  const { t, i18n } = useTranslation();
  const person = usePeople()(shownAuthor(message));
  const clock = useClock();
  const timeZone = useTimeZone();
  // A message from a shared channel's other side names its author there;
  // the account it is posted as names that workspace. A webhook's message
  // may name the name it posts under.
  const author = message.persona
    ? message.persona.name
    : message.origin
      ? message.origin.authorName || t('chat.message.removedAuthor')
      : person.displayName;
  const time = new Date(message.createdAt).toLocaleTimeString(regional(i18n.language), {
    hour: '2-digit',
    minute: '2-digit',
    ...zoned(timeZone),
    ...clock,
  });
  const workflow = (asked(message) ? message.command : message.automation)?.workflowName;
  const key =
    workflow !== undefined
      ? 'chat.message.automationLabel'
      : message.authorKind === 'agent'
        ? 'chat.message.agentLabel'
        : 'chat.message.label';
  return { person, author, time, label: t(key, { name: author, time, workflow }) };
}
