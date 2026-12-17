// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail, RecordStatus } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { RecordRow } from '../../../ui/lists/collection';
import type { Workflow } from '../queries';
import { WorkflowState, useOwner, useTrigger } from './describe';

/** A workflow as a row: its channel where the page does not name it, what
 * starts it and whom it acts for, and its state; the row opens it. */
export function WorkflowRow({
  workflow,
  place,
  onOpen,
}: {
  workflow: Workflow;
  place?: string | undefined;
  onOpen: () => void;
}) {
  const { t } = useTranslation();
  const trigger = useTrigger();
  const owner = useOwner();
  const detail = [place, trigger(workflow), t('workflows.actsFor', { name: owner(workflow) })];
  return (
    <RecordRow title={workflow.name} onOpen={onOpen}>
      <RecordDetail>{detail.filter(Boolean).join(' · ')}</RecordDetail>
      <RecordStatus>
        <WorkflowState workflow={workflow} />
      </RecordStatus>
    </RecordRow>
  );
}
