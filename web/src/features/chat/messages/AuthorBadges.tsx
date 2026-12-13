// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Badge } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { Message } from '..';
import { usePeople } from '../../people/directory';

/** What kind of account wrote a message, beside its name: "App" for a
 * service account (an integration or a script), "App of Ada" for a
 * person's own (their AI tool, which reads what it is sent), "Assistant"
 * for an AI assistant, nothing for a person. */
export function KindBadge({ kind, authorId }: { kind: Message['authorKind']; authorId: string }) {
  const { t } = useTranslation();
  const people = usePeople();
  if (kind === 'person') return null;
  const owner = kind === 'service' ? people(authorId).ownerId : undefined;
  const badge =
    kind === 'assistant'
      ? { tone: 'inferred' as const, text: t('chat.message.assistant') }
      : {
          tone: 'quiet' as const,
          text: owner
            ? t('chat.message.appOf', { name: people(owner).displayName })
            : t('chat.message.app'),
        };
  return (
    <>
      <Badge tone={badge.tone} track="prose">
        {badge.text}
      </Badge>{' '}
    </>
  );
}

/** Beside a relayed message's author: the other workspace of the shared
 * channel, which its account is named after. */
export function OriginBadge({ accountId }: { accountId: string }) {
  const workspace = usePeople()(accountId).displayName;
  return (
    <>
      <Badge tone="quiet" track="prose">
        {workspace}
      </Badge>{' '}
    </>
  );
}
