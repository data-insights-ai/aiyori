// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Badge } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { Message } from '../..';
import { usePeople } from '../../../people/directory';

/** What wrote a message that no person wrote, beside its name (docs/explanation/agents.md,
 * "One thing: the agent"): "Agent" for one that runs in Aiyori, "Agent ·
 * outside" and the host its webhook sends to for one that runs outside,
 * so a reader sees that what it read left Aiyori, each "of Ada" for a
 * person's own; "Workflow" or "System" for the accounts that are no
 * agent; nothing for a person. An agent's title and a hidden line say
 * that every call of it is logged. */
export function KindBadge({ kind, authorId }: { kind: Message['authorKind']; authorId: string }) {
  const { t } = useTranslation();
  const people = usePeople();
  if (kind === 'person') return null;
  if (kind !== 'agent')
    return (
      <>
        <Badge tone="quiet" track="prose">
          {t(kind === 'workflow' ? 'chat.message.workflow' : 'chat.message.system')}
        </Badge>{' '}
      </>
    );
  const author = people(authorId);
  const owner = author.ownerId;
  const outside = author.runtime === 'external';
  const text = [
    owner
      ? t('chat.message.agentOf', { name: people(owner).displayName })
      : t('chat.message.agent'),
    outside ? t('chat.message.outside') : undefined,
    outside ? author.host : undefined,
  ]
    .filter(Boolean)
    .join(' · ');
  const logged = t('chat.message.agentLogged');
  return (
    <>
      <span title={logged}>
        <Badge tone={outside ? 'quiet' : 'inferred'} track="prose">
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
 * (docs/explanation/workflows.md, "Identity"): "for Ann, by workflow X", as automation. */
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
