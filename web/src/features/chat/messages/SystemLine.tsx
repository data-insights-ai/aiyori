// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import type { Message } from '..';
import { usePeople } from '../../people/directory';
import { usePreferenceValues } from '../../people/preferences';
import './messages.css';

type SystemEvent = NonNullable<Message['system']>;

const joinLeave: ReadonlySet<SystemEvent['kind']> = new Set(['joined', 'left', 'added', 'removed']);

/** The messages the person sees: system messages of people joining and
 * leaving only while their preference shows them (joinLeave). */
export function useShownMessages(items: Message[]): Message[] {
  const { joinLeave: shown } = usePreferenceValues();
  return shown ? items : items.filter((m) => !m.system || !joinLeave.has(m.system.kind));
}

/** A system message in words: who did what, in the reader's language. */
export function useSystemText(): (m: Message) => string {
  const { t } = useTranslation();
  const people = usePeople();
  return (m) => {
    const s = m.system;
    if (!s) return '';
    const actor = people(m.authorId).displayName;
    const name = s.userId ? people(s.userId).displayName : '';
    const cleared = (s.kind === 'topic' || s.kind === 'description') && !s.to;
    return t(`chat.system.${s.kind}${cleared ? 'Cleared' : ''}`, {
      actor,
      name,
      from: s.from ?? '',
      to: s.to ?? '',
    });
  };
}

/** A system message as a compact line: what changed and when, with no
 * actions (it takes no replies, reactions or edits). */
export function SystemLine({ message, time }: { message: Message; time: string }) {
  const text = useSystemText()(message);
  return (
    <p className="msg-system">
      <time className="msg-time" dateTime={message.createdAt}>
        {time}
      </time>{' '}
      {text}
    </p>
  );
}
