// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Loading, Page } from '@data-insights-ai/ui';
import { Link, getRouteApi } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { usePageTitle } from '../../../app/pageTitle';
import { ErrorText } from '../../../ui/ErrorText';
import { builderLink } from '../builderLink';
import { useStoredWorkflow } from '../editor';
import type { Workflow } from '../queries';
import { Builder } from './Builder';

const existing = getRouteApi('/signed-in/workflows/$workflowId');
const fresh = getRouteApi('/signed-in/workflows/new');

/** The list a builder goes back to: the admins' overview when it opened
 * it or for a workspace workflow, else the channel's Workflows tab. */
function backLink(channelId: string | undefined, admin: boolean) {
  if (admin || channelId === undefined) return <Link to="/admin/workflows" />;
  return <Link to="/channels/$channelId/details/$tab" params={{ channelId, tab: 'workflows' }} />;
}

/** /workflows/$workflowId: the builder of one workflow. */
export function WorkflowBuilderPage() {
  const { t } = useTranslation();
  const { workflowId } = existing.useParams();
  const { from } = existing.useSearch();
  const workflow = useStoredWorkflow(workflowId, true);
  usePageTitle(workflow.data?.name ?? t('workflows.builder.title'));
  const w = workflow.data;
  return (
    <Page width="full">
      {w ? (
        <Builder
          key={w.id}
          channelId={w.scope === 'channel' ? w.channelId : undefined}
          workflow={w}
          back={backLink(w.channelId, from === 'admin' || w.scope === 'workspace')}
          backLabel={t('workflows.tab')}
          onSaved={() => undefined}
        />
      ) : workflow.error ? (
        <ErrorText error={workflow.error} />
      ) : (
        <Loading label={t('ui.loading')} />
      )}
    </Page>
  );
}

/** /workflows/new: the builder of a new workflow of the channel the
 * address names, or of the workspace without one; once saved, the
 * address is the workflow's own. */
export function NewWorkflowPage() {
  const { t } = useTranslation();
  const { channel, from } = fresh.useSearch();
  const navigate = fresh.useNavigate();
  usePageTitle(t('workflows.editor.newTitle'));
  return (
    <Page width="full">
      <Builder
        key={channel ?? 'workspace'}
        channelId={channel}
        back={backLink(channel, from === 'admin')}
        backLabel={t('workflows.tab')}
        onSaved={(saved: Workflow) => {
          void navigate({ ...builderLink(saved.id, from), replace: true });
        }}
      />
    </Page>
  );
}
