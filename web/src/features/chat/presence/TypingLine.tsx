// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { isolated } from '..';
import { useMe } from '../../identity';
import { useTyping } from './typing';
import { useNames } from '../../people/directory';

/** "Bob is typing…" under a composer, for the channel or one of its
 * threads. The line is always there, so a screen reader hears it change
 * (a polite live region). */
export function TypingLine({
  channelId,
  threadRootId,
}: {
  channelId: string;
  threadRootId?: string;
}) {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  const name = useNames();
  const people = useTyping(channelId, threadRootId)
    .filter((id) => id !== me)
    .map((id) => isolated(name(id)));
  const [first, second] = people;
  let text = '';
  if (people.length > 2) text = t('people.typing.several');
  else if (first && second) text = t('people.typing.two', { first, second });
  else if (first) text = t('people.typing.one', { name: first });
  return (
    <p className="typing" aria-live="polite">
      {text}
    </p>
  );
}
