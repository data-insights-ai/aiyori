// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordDetail, RecordStatus } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { Collection, RecordRow } from '../../../ui/lists/collection';
import { builderLink } from '../builderLink';
import type { Workflow } from '../queries';
import { useWorkflowName } from '../workflowName';
import {
  WorkflowState,
  useCommandShadowed,
  useCommandTaken,
  useLabelOf,
  useOwner,
  useTrigger,
} from './describe';
import { useOpenedWorkflow } from './link';
import { WorkflowRecord } from './WorkflowRecord';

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
  const name = useWorkflowName();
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
    <RecordRow title={name(workflow)} onOpen={onOpen}>
      <RecordDetail>{detail.filter(Boolean).join(' · ')}</RecordDetail>
      <RecordStatus>
        <WorkflowState workflow={workflow} />
      </RecordStatus>
    </RecordRow>
  );
}

/** A page's workflows as a collection of rows, each opening its record
 * (`?workflow=`), with that record, a proposed one its builder: a channel's or the caller's own. */
export function WorkflowCollection({
  workflows,
  pending,
  error,
  title,
  note,
  newLabel,
  onNew,
  empty,
}: {
  workflows: readonly Workflow[] | undefined;
  pending: boolean;
  error: Error | null;
  title: string;
  note: string;
  newLabel: string;
  onNew: (() => void) | undefined;
  empty: { title: string; body: string };
}) {
  const opened = useOpenedWorkflow();
  const navigate = useNavigate();
  return (
    <>
      <Collection
        title={title}
        note={note}
        newLabel={newLabel}
        onNew={onNew}
        pending={pending}
        error={<ErrorText error={error} />}
        empty={workflows?.length === 0 && empty}
      >
        {workflows?.map((w) => (
          <WorkflowRow
            key={w.id}
            workflow={w}
            onOpen={() => {
              if (w.proposal) void navigate(builderLink(w.id));
              else opened.open(w.id);
            }}
          />
        ))}
      </Collection>
      <WorkflowRecord workflows={workflows} />
    </>
  );
}
