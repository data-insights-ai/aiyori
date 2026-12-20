// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Badge } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { Message } from '..';
import { usePeople } from '../../people/directory';

/** What kind of agent wrote a message, beside its name, by where its work
 * runs (ADR 0040): "Assistant" for one that runs in Aiyori, "Outside
 * agent" for a service account Aiyori asks at its own host, "App" for any
 * other (an integration or a script), each "of Ada" for a person's own;
 * nothing for a person. Its title and a hidden line say that every call
 * of an agent is logged. */
export function KindBadge({ kind, authorId }: { kind: Message['authorKind']; authorId: string }) {
  const { t } = useTranslation();
  const people = usePeople();
  if (kind === 'person') return null;
  const author = people(authorId);
  const owner = kind === 'service' ? author.ownerId : undefined;
  const name =
    kind === 'assistant' ? 'assistant' : author.runtime === 'external' ? 'outsideAgent' : 'app';
  const text = owner
    ? t(`chat.message.${name}Of`, { name: people(owner).displayName })
    : t(`chat.message.${name}`);
  const logged = t('chat.message.agentLogged');
  return (
    <>
      <span title={logged}>
        <Badge tone={kind === 'assistant' ? 'inferred' : 'quiet'} track="prose">
          {text}
        </Badge>
        <span className="sr-only"> {logged}</span>
      </span>{' '}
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

/** Beside a person's message that their own workflow posted for them
 * (ADR 0037, "Identity"): "for Ann, by workflow X", as automation. */
export function AutomationBadge({ automation }: { automation: Message['automation'] }) {
  const { t } = useTranslation();
  if (!automation) return null;
  return (
    <>
      <Badge tone="quiet" track="prose">
        {t('chat.message.byWorkflow', { name: automation.workflowName })}
      </Badge>{' '}
    </>
  );
}
