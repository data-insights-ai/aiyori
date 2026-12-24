// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextLink } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { useMe } from '../../identity';
import type { Proposal } from '../../notify';
import { usePersonLookup } from '../../people/directory';
import { builderLink } from '../builderLink';
import { WaitingItem } from '../WaitingItem';

/** What a workflowReview proposal holds (WorkflowReview). */
interface Details {
  workflowId?: string;
  name?: string;
  /** Proposed by an assistant, not copied. */
  draft?: boolean;
}

/** A workflow that waits for the person to check it, in Waiting for you:
 * one an assistant proposed, which its builder shows, or their own
 * recurring task copied paused, in Settings → Workflows. It is decided
 * there, by enabling or deleting it. */
export function ReviewItem({ proposal }: { proposal: Proposal }) {
  const { t } = useTranslation();
  const lookup = usePersonLookup();
  const me = useMe().data?.id;
  const { workflowId, name, draft } = proposal.details as Details;
  const link = draft
    ? builderLink(workflowId ?? '')
    : { to: '/settings/workflows' as const, search: { workflow: workflowId ?? '' } };
  const action = workflowId && (
    <TextLink render={<Link {...link} />}>{t('workflows.own.openReview')}</TextLink>
  );
  // One proposed with a key of the person's own names nobody else.
  const by = proposal.proposedBy;
  const proposed =
    by === me
      ? t('workflows.draft.waiting')
      : t('workflows.draft.waitingBy', {
          name: lookup(by)?.displayName ?? t('workflows.draft.someAgent'),
        });
  return (
    <WaitingItem title={t('workflows.own.review', { name: name ?? '' })} action={action}>
      {draft ? proposed : t('workflows.reason.review')}
    </WaitingItem>
  );
}
