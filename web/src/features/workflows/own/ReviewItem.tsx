// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextLink } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import type { Proposal } from '../../notify';
import { WaitingItem } from '../WaitingItem';

/** What a workflowReview proposal holds (WorkflowReview). */
interface Details {
  workflowId?: string;
  name?: string;
}

/** A workflow of the person's own, copied from a recurring task paused,
 * in Waiting for you: it is decided by enabling or deleting it, so the
 * item opens it in Settings → Workflows. */
export function ReviewItem({ proposal }: { proposal: Proposal }) {
  const { t } = useTranslation();
  const { workflowId, name } = proposal.details as Details;
  const action = workflowId && (
    <TextLink render={<Link to="/settings/workflows" search={{ workflow: workflowId }} />}>
      {t('workflows.own.openReview')}
    </TextLink>
  );
  return (
    <WaitingItem title={t('workflows.own.review', { name: name ?? '' })} action={action}>
      {t('workflows.reason.review')}
    </WaitingItem>
  );
}
