// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail, RecordStatus } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { RecordRow } from '../../../ui/lists/collection';
import type { Workflow } from '../queries';
import {
  WorkflowState,
  useCommandShadowed,
  useCommandTaken,
  useLabelOf,
  useOwner,
  useTrigger,
} from './describe';

/** A workflow as a row: its channel where the page does not name it, or
 * the label that brings a workspace workflow, what starts it, whom it
 * acts for and where a channel's own workflow has its command, and its
 * state; the row opens it. */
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
  const labelOf = useLabelOf();
  const taken = useCommandTaken();
  const shadowed = useCommandShadowed();
  const detail = [
    labelOf(workflow) ?? place,
    trigger(workflow),
    t('workflows.actsFor', { name: owner(workflow) }),
    taken(workflow) ?? shadowed(workflow),
  ];
  return (
    <RecordRow title={workflow.name} onOpen={onOpen}>
      <RecordDetail>{detail.filter(Boolean).join(' · ')}</RecordDetail>
      <RecordStatus>
        <WorkflowState workflow={workflow} />
      </RecordStatus>
    </RecordRow>
  );
}
