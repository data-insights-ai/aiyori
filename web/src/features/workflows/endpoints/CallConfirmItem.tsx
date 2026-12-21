// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextLink } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import type { Proposal } from '../../notify';
import { WaitingItem } from '../WaitingItem';

/** What a callConfirm proposal holds (WorkflowCallConfirmation). */
interface Details {
  workflowId?: string;
  scope?: string;
  name?: string;
}

/** A workflow whose calls wait for the person to confirm them, in Waiting
 * for you: it is confirmed with the workflow's Confirm calls, in this
 * browser session, so the item opens the workflow there, in its channel's
 * Workflows tab, Settings → Workflows for one's own, or the admins'
 * overview for a workspace workflow. */
export function CallConfirmItem({ proposal }: { proposal: Proposal }) {
  const { t } = useTranslation();
  const { workflowId, scope, name } = proposal.details as Details;
  const title = t('workflows.endpoints.waiting', { name: name ?? '' });
  const search = { workflow: workflowId ?? '' };
  const link = linkOf(scope, proposal.channelId, search);
  const action = workflowId && (
    <TextLink render={<Link {...link} />}>{t('workflows.endpoints.open')}</TextLink>
  );
  return (
    <WaitingItem title={title} action={action}>
      {t('workflows.endpoints.unconfirmed')}
    </WaitingItem>
  );
}

/** Where a workflow of scope opens with its record. */
function linkOf(
  scope: string | undefined,
  channelId: string | undefined,
  search: { workflow: string },
) {
  if (scope === 'person') return { to: '/settings/workflows' as const, search };
  if (scope !== 'workspace' && channelId)
    return {
      to: '/channels/$channelId/details/$tab' as const,
      params: { channelId, tab: 'workflows' },
      search,
    };
  return { to: '/admin/workflows' as const, search };
}
