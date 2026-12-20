// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Notice,
  NoticeAction,
  NoticeIcon,
  NoticeText,
  NoticeTitle,
  TextLink,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { Workflow } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import type { Proposal } from '../../notify';

/** What a callConfirm proposal holds (WorkflowCallConfirmation). */
interface Details {
  workflowId?: string;
  scope?: string;
  name?: string;
}

/** A workflow whose calls wait for the person to confirm them, in Waiting
 * for you: it is confirmed with the workflow's Confirm calls, in this
 * browser session, so the item opens the workflow there, in its channel's
 * Workflows tab or, for a workspace workflow, in the admins' overview. */
export function CallConfirmItem({ proposal }: { proposal: Proposal }) {
  const { t } = useTranslation();
  const { workflowId, scope, name } = proposal.details as Details;
  const title = t('workflows.endpoints.waiting', { name: name ?? '' });
  const search = { workflow: workflowId ?? '' };
  const link =
    scope !== 'workspace' && proposal.channelId
      ? {
          to: '/channels/$channelId/details/$tab' as const,
          params: { channelId: proposal.channelId, tab: 'workflows' },
          search,
        }
      : { to: '/admin/workflows' as const, search };
  return (
    <section aria-label={title}>
      <Notice tone="neutral">
        <NoticeIcon>
          <Workflow />
        </NoticeIcon>
        <NoticeText>
          <NoticeTitle>{title}</NoticeTitle>
          {t('workflows.endpoints.unconfirmed')}
        </NoticeText>
        {workflowId && (
          <NoticeAction>
            <TextLink render={<Link {...link} />}>{t('workflows.endpoints.open')}</TextLink>
          </NoticeAction>
        )}
      </Notice>
    </section>
  );
}
