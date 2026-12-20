// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { WorkflowEditor } from '../editor';
import { useOwnWorkflows } from '../queries';
import { WorkflowCollection } from '../record';

/**
 * Settings → Workflows: the caller's own workflows (scope person), which
 * nobody else sees, admins neither. They act as the caller wherever they
 * may act, every message marked as automation on their behalf, and their
 * agent steps are paid by the caller's personal side. A row opens the
 * workflow with its runs; "New workflow" opens the editor, which asks
 * for the place of each step. Changes reach the page as workflow.changed
 * on the caller's own topic; nothing polls.
 */
export function OwnWorkflows() {
  const { t } = useTranslation();
  const list = useOwnWorkflows();
  const [creating, setCreating] = useState(false);
  return (
    <>
      <WorkflowCollection
        workflows={list.data}
        pending={list.isPending}
        error={list.error}
        title={t('workflows.own.title')}
        note={t('workflows.own.intro')}
        newLabel={t('workflows.list.new')}
        onNew={() => {
          setCreating(true);
        }}
        empty={{ title: t('workflows.own.none'), body: t('workflows.own.noneBody') }}
      />
      {creating && (
        <WorkflowEditor
          channelId={undefined}
          personal
          onClose={() => {
            setCreating(false);
          }}
        />
      )}
    </>
  );
}
